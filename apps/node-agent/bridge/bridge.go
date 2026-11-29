package bridge

import (
	"context"
	"crypto"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	agent "xlb/node-agent"
)

type Config struct {
	ListenAddress     string
	RemoteURL         string
	RemoteDialAddress string
	ProtectSocket     func(uintptr) error
	OnFailure         func(FailureStage)
	ServerRoots       *x509.CertPool
	DeviceCertificate tls.Certificate
	LocalUsername     string
	LocalPassword     string
}

// FailureStage is a deliberately coarse, credential-free diagnostic signal.
type FailureStage uint8

const (
	FailureSocketProtection FailureStage = iota + 1
	FailureRemoteTransport
	FailureRemoteRejected
	FailureClientSigner
	FailureRemoteCertificate
	FailureRemoteTLSAlert
	FailureRemoteDial
	FailureRemoteEarlyClose
)

type Bridge struct {
	identity  agent.DeviceCertificateIdentity
	remoteURL *url.URL
	client    *http.Client
	transport *http.Transport
	ctx       context.Context
	cancel    context.CancelFunc
	closeOnce sync.Once
	closeErr  error
	// Lock order is sessionMu then heartbeatMu; heartbeat I/O releases sessionMu first.
	sessionMu     sync.Mutex
	heartbeatMu   sync.Mutex
	activeTunnels int
	connected     bool
	heartbeatTick time.Duration
	lifecycleMu   sync.Mutex
	handlers      sync.WaitGroup
	localClients  map[net.Conn]struct{}
	closing       bool
	credentialsMu sync.RWMutex
	listener      net.Listener
	localUser     []byte
	localPass     []byte
	onFailure     func(FailureStage)
}

func New(config Config) (*Bridge, error) {
	return newWithHeartbeatInterval(config, 20*time.Second)
}

func newWithHeartbeatInterval(config Config, heartbeatInterval time.Duration) (*Bridge, error) {
	if heartbeatInterval <= 0 {
		return nil, errors.New("bridge heartbeat interval must be positive")
	}
	listenHost, _, err := net.SplitHostPort(config.ListenAddress)
	if err != nil || !isLoopbackHost(listenHost) {
		return nil, errors.New("bridge listener must use a valid loopback address")
	}
	remote, err := url.Parse(config.RemoteURL)
	if err != nil || remote.Scheme != "https" || remote.Hostname() == "" || remote.User != nil || remote.RawQuery != "" || remote.Fragment != "" {
		return nil, errors.New("bridge remote URL must be an HTTPS origin without credentials or query")
	}
	if config.ServerRoots == nil {
		return nil, errors.New("a trusted node CA is required")
	}
	if config.RemoteDialAddress != "" {
		dialHost, _, splitErr := net.SplitHostPort(config.RemoteDialAddress)
		if splitErr != nil || !isLoopbackHost(dialHost) {
			return nil, errors.New("test bridge remote dial address must be loopback")
		}
	}
	if (config.LocalUsername == "") != (config.LocalPassword == "") ||
		len(config.LocalUsername) > 255 || len(config.LocalPassword) > 255 ||
		strings.ContainsRune(config.LocalUsername, '\x00') || strings.ContainsRune(config.LocalPassword, '\x00') {
		return nil, errors.New("local SOCKS credentials are invalid")
	}
	certificate := config.DeviceCertificate
	if len(certificate.Certificate) == 0 || certificate.PrivateKey == nil {
		return nil, errors.New("a proof-capable device certificate and signer are required")
	}
	leaf := certificate.Leaf
	if leaf == nil {
		leaf, err = x509.ParseCertificate(certificate.Certificate[0])
		if err != nil {
			return nil, errors.New("device certificate is invalid")
		}
		certificate.Leaf = leaf
	}
	identity, err := agent.DeviceIdentityFromCertificate(leaf)
	if err != nil {
		return nil, errors.New("device certificate has no valid XLB peer proof")
	}
	signer, ok := certificate.PrivateKey.(crypto.Signer)
	if !ok {
		return nil, errors.New("device certificate private key must be a crypto.Signer")
	}
	publicDER, err := x509.MarshalPKIXPublicKey(signer.Public())
	if err != nil || fingerprint(publicDER) != fingerprint(leaf.RawSubjectPublicKeyInfo) {
		return nil, errors.New("device certificate public key does not match its signer")
	}
	serverName := remote.Hostname()

	ctx, cancel := context.WithCancel(context.Background())
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	if config.ProtectSocket != nil {
		dialer.Control = func(_, _ string, raw syscall.RawConn) error {
			var protectErr error
			if err := raw.Control(func(fd uintptr) { protectErr = config.ProtectSocket(fd) }); err != nil {
				if config.OnFailure != nil {
					config.OnFailure(FailureSocketProtection)
				}
				return err
			}
			if protectErr != nil && config.OnFailure != nil {
				config.OnFailure(FailureSocketProtection)
			}
			return protectErr
		}
	}
	transport := &http.Transport{
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS13, RootCAs: config.ServerRoots, ServerName: serverName,
			Certificates: []tls.Certificate{certificate}, NextProtos: []string{"h2", "http/1.1"},
		},
		ForceAttemptHTTP2:     true,
		MaxConnsPerHost:       1,
		MaxIdleConns:          1,
		MaxIdleConnsPerHost:   1,
		IdleConnTimeout:       45 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
	}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if config.RemoteDialAddress != "" {
			address = config.RemoteDialAddress
		}
		return dialer.DialContext(ctx, network, address)
	}
	bridge := &Bridge{
		identity: identity, remoteURL: remote, client: &http.Client{Transport: transport},
		transport: transport, ctx: ctx, cancel: cancel,
		localClients: make(map[net.Conn]struct{}),
		localUser:    []byte(config.LocalUsername), localPass: []byte(config.LocalPassword),
		heartbeatTick: heartbeatInterval, onFailure: config.OnFailure,
	}
	go bridge.heartbeatLoop()
	return bridge, nil
}

func (bridge *Bridge) Serve(listener net.Listener) error {
	if listener == nil {
		return errors.New("bridge listener is required")
	}
	address, ok := listener.Addr().(*net.TCPAddr)
	if !ok || address.IP == nil || !address.IP.IsLoopback() {
		return errors.New("bridge listener must bind to loopback")
	}
	bridge.lifecycleMu.Lock()
	if bridge.closing {
		bridge.lifecycleMu.Unlock()
		return errors.New("bridge is closed")
	}
	bridge.listener = listener
	bridge.lifecycleMu.Unlock()
	for {
		connection, err := listener.Accept()
		if err != nil {
			select {
			case <-bridge.ctx.Done():
				return nil
			default:
			}
			return err
		}
		bridge.lifecycleMu.Lock()
		if bridge.closing {
			bridge.lifecycleMu.Unlock()
			_ = connection.Close()
			return nil
		}
		bridge.localClients[connection] = struct{}{}
		bridge.handlers.Add(1)
		bridge.lifecycleMu.Unlock()
		go func() {
			defer bridge.handlers.Done()
			defer func() {
				bridge.lifecycleMu.Lock()
				delete(bridge.localClients, connection)
				bridge.lifecycleMu.Unlock()
			}()
			bridge.serveSOCKSConnection(connection)
		}()
	}
}

func (bridge *Bridge) Close() error {
	bridge.closeOnce.Do(func() {
		bridge.lifecycleMu.Lock()
		bridge.closing = true
		listener := bridge.listener
		clients := make([]net.Conn, 0, len(bridge.localClients))
		for connection := range bridge.localClients {
			clients = append(clients, connection)
		}
		bridge.lifecycleMu.Unlock()
		bridge.cancel()
		if listener != nil {
			_ = listener.Close()
		}
		for _, connection := range clients {
			_ = connection.Close()
		}
		done := make(chan struct{})
		go func() {
			bridge.handlers.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
		bridge.sessionMu.Lock()
		bridge.closeErr = bridge.disconnectIdleSessionLocked()
		bridge.sessionMu.Unlock()
		bridge.credentialsMu.Lock()
		for index := range bridge.localUser {
			bridge.localUser[index] = 0
		}
		for index := range bridge.localPass {
			bridge.localPass[index] = 0
		}
		bridge.credentialsMu.Unlock()
	})
	return bridge.closeErr
}

func (bridge *Bridge) disconnectRemoteSession() error {
	requestContext, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestContext, http.MethodPost,
		bridge.endpoint("/v1/tunnel/disconnect", nil), nil)
	if err != nil {
		return err
	}
	response, err := bridge.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusNotFound {
		return fmt.Errorf("node tunnel session disconnect returned status %d", response.StatusCode)
	}
	return nil
}

func (bridge *Bridge) disconnectIdleSessionLocked() error {
	bridge.heartbeatMu.Lock()
	defer bridge.heartbeatMu.Unlock()
	var err error
	if bridge.connected {
		bridge.connected = false
		err = bridge.disconnectRemoteSession()
	}
	bridge.transport.CloseIdleConnections()
	return err
}

func (bridge *Bridge) finishTunnel() {
	bridge.sessionMu.Lock()
	defer bridge.sessionMu.Unlock()
	if bridge.activeTunnels > 0 {
		bridge.activeTunnels--
	}
	if bridge.activeTunnels == 0 {
		_ = bridge.disconnectIdleSessionLocked()
	}
}

func (bridge *Bridge) beginTunnel() error {
	bridge.sessionMu.Lock()
	defer bridge.sessionMu.Unlock()
	if bridge.ctx.Err() != nil {
		return errors.New("bridge is closed")
	}
	bridge.activeTunnels++
	return nil
}

func (bridge *Bridge) heartbeatLoop() {
	ticker := time.NewTicker(bridge.heartbeatTick)
	defer ticker.Stop()
	for {
		select {
		case <-bridge.ctx.Done():
			return
		case <-ticker.C:
			bridge.sessionMu.Lock()
			if !bridge.connected || bridge.activeTunnels == 0 {
				bridge.sessionMu.Unlock()
				continue
			}
			bridge.heartbeatMu.Lock()
			bridge.sessionMu.Unlock()
			request, err := http.NewRequestWithContext(bridge.ctx, http.MethodPost,
				bridge.endpoint("/v1/tunnel/heartbeat", nil), nil)
			if err != nil {
				bridge.heartbeatMu.Unlock()
				continue
			}
			response, err := bridge.client.Do(request)
			if err != nil {
				bridge.transport.CloseIdleConnections()
				bridge.heartbeatMu.Unlock()
				continue
			}
			response.Body.Close()
			authorizationRejected := response.StatusCode == http.StatusUnauthorized ||
				response.StatusCode == http.StatusForbidden
			if response.StatusCode != http.StatusOK {
				bridge.transport.CloseIdleConnections()
			}
			bridge.heartbeatMu.Unlock()
			if authorizationRejected {
				_ = bridge.Close()
				return
			}
		}
	}
}

func (bridge *Bridge) serveSOCKSConnection(connection net.Conn) {
	defer connection.Close()
	_ = connection.SetDeadline(time.Now().Add(10 * time.Second))
	var greeting [2]byte
	if _, err := io.ReadFull(connection, greeting[:]); err != nil || greeting[0] != 5 || greeting[1] == 0 {
		return
	}
	methods := make([]byte, int(greeting[1]))
	if _, err := io.ReadFull(connection, methods); err != nil {
		return
	}
	noAuth := false
	usernamePassword := false
	for _, method := range methods {
		if method == 0 {
			noAuth = true
		}
		if method == 2 {
			usernamePassword = true
		}
	}
	authMethod := byte(0)
	if bridge.requiresSOCKSUserPassword() {
		if !usernamePassword {
			_, _ = connection.Write([]byte{5, 0xff})
			return
		}
		authMethod = 2
	} else if !noAuth {
		_, _ = connection.Write([]byte{5, 0xff})
		return
	}
	if _, err := connection.Write([]byte{5, authMethod}); err != nil {
		return
	}
	if authMethod == 2 && !bridge.authenticateSOCKSUserPassword(connection) {
		return
	}
	var requestHeader [4]byte
	if _, err := io.ReadFull(connection, requestHeader[:]); err != nil || requestHeader[0] != 5 {
		return
	}
	if requestHeader[1] != 1 || requestHeader[2] != 0 {
		_ = writeSOCKSReply(connection, 7)
		return
	}
	host, err := readSOCKSHost(connection, requestHeader[3])
	if err != nil {
		_ = writeSOCKSReply(connection, 8)
		return
	}
	var portBytes [2]byte
	if _, err := io.ReadFull(connection, portBytes[:]); err != nil {
		return
	}
	port := binary.BigEndian.Uint16(portBytes[:])
	if port != 80 && port != 443 {
		_ = writeSOCKSReply(connection, 2)
		return
	}
	_ = connection.SetDeadline(time.Time{})
	if err := bridge.openTunnel(connection, host, port); err != nil {
		_ = writeSOCKSReply(connection, 5)
	}
}

func (bridge *Bridge) authenticateSOCKSUserPassword(connection net.Conn) bool {
	var header [2]byte
	if _, err := io.ReadFull(connection, header[:]); err != nil || header[0] != 1 || header[1] == 0 {
		return false
	}
	username := make([]byte, int(header[1]))
	if _, err := io.ReadFull(connection, username); err != nil {
		return false
	}
	var passwordLength [1]byte
	if _, err := io.ReadFull(connection, passwordLength[:]); err != nil || passwordLength[0] == 0 {
		return false
	}
	password := make([]byte, int(passwordLength[0]))
	if _, err := io.ReadFull(connection, password); err != nil {
		return false
	}
	bridge.credentialsMu.RLock()
	valid := subtle.ConstantTimeCompare(username, bridge.localUser) &
		subtle.ConstantTimeCompare(password, bridge.localPass)
	bridge.credentialsMu.RUnlock()
	status := byte(1)
	if valid == 1 {
		status = 0
	}
	if _, err := connection.Write([]byte{1, status}); err != nil {
		return false
	}
	return valid == 1
}

func (bridge *Bridge) requiresSOCKSUserPassword() bool {
	bridge.credentialsMu.RLock()
	defer bridge.credentialsMu.RUnlock()
	return len(bridge.localUser) > 0
}

func (bridge *Bridge) openTunnel(local net.Conn, host string, port uint16) error {
	if err := bridge.beginTunnel(); err != nil {
		return err
	}
	defer bridge.finishTunnel()
	context, cancel := context.WithCancel(bridge.ctx)
	defer cancel()
	pipeReader, pipeWriter := io.Pipe()
	query := url.Values{"host": []string{host}, "port": []string{strconv.Itoa(int(port))}}
	request, err := http.NewRequestWithContext(context, http.MethodPost, bridge.endpoint("/v1/tunnel/connect", query), pipeReader)
	if err != nil {
		pipeReader.Close()
		pipeWriter.Close()
		return err
	}
	request.Header.Set("Content-Type", "application/octet-stream")
	request.ContentLength = -1
	uplink := make(chan error, 1)
	go func() {
		_, copyErr := io.Copy(pipeWriter, local)
		_ = pipeWriter.CloseWithError(copyErr)
		uplink <- copyErr
	}()
	response, err := bridge.client.Do(request)
	if err != nil {
		bridge.reportFailure(classifyRemoteTransportFailure(err))
		cancel()
		_ = pipeReader.CloseWithError(err)
		_ = pipeWriter.CloseWithError(err)
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		bridge.reportFailure(FailureRemoteRejected)
		cancel()
		_ = pipeReader.Close()
		_ = pipeWriter.Close()
		return fmt.Errorf("node data plane rejected the device connection: %d", response.StatusCode)
	}
	bridge.sessionMu.Lock()
	bridge.connected = true
	bridge.sessionMu.Unlock()
	if err := writeSOCKSReply(local, 0); err != nil {
		cancel()
		_ = pipeReader.CloseWithError(err)
		return err
	}
	downlinkErr := make(chan error, 1)
	go func() {
		_, copyErr := io.Copy(local, response.Body)
		downlinkErr <- copyErr
	}()
	select {
	case <-context.Done():
	case <-downlinkErr:
		cancel()
	}
	_ = local.Close()
	cancel()
	_ = pipeReader.Close()
	_ = pipeWriter.Close()
	<-uplink
	return nil
}

func (bridge *Bridge) reportFailure(stage FailureStage) {
	if bridge.onFailure != nil {
		bridge.onFailure(stage)
	}
}

func classifyRemoteTransportFailure(err error) FailureStage {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return FailureRemoteEarlyClose
	}
	var verificationError *tls.CertificateVerificationError
	var hostnameError x509.HostnameError
	var authorityError x509.UnknownAuthorityError
	if errors.As(err, &verificationError) || errors.As(err, &hostnameError) || errors.As(err, &authorityError) {
		return FailureRemoteCertificate
	}
	var alertError tls.AlertError
	if errors.As(err, &alertError) {
		return FailureRemoteTLSAlert
	}
	var operationError *net.OpError
	if errors.As(err, &operationError) && operationError.Op == "dial" {
		return FailureRemoteDial
	}
	return FailureRemoteTransport
}

func (bridge *Bridge) endpoint(path string, query url.Values) string {
	endpoint := *bridge.remoteURL
	endpoint.Path = strings.TrimSuffix(endpoint.Path, "/") + path
	if query != nil {
		endpoint.RawQuery = query.Encode()
	}
	return endpoint.String()
}

func readSOCKSHost(connection net.Conn, addressType byte) (string, error) {
	switch addressType {
	case 1:
		var value [4]byte
		if _, err := io.ReadFull(connection, value[:]); err != nil {
			return "", err
		}
		return net.IP(value[:]).String(), nil
	case 3:
		var size [1]byte
		if _, err := io.ReadFull(connection, size[:]); err != nil || size[0] == 0 {
			return "", errors.New("empty SOCKS domain")
		}
		value := make([]byte, int(size[0]))
		if _, err := io.ReadFull(connection, value); err != nil {
			return "", err
		}
		return string(value), nil
	case 4:
		var value [16]byte
		if _, err := io.ReadFull(connection, value[:]); err != nil {
			return "", err
		}
		return net.IP(value[:]).String(), nil
	default:
		return "", errors.New("unsupported SOCKS address type")
	}
}

func writeSOCKSReply(connection net.Conn, reply byte) error {
	_, err := connection.Write([]byte{5, reply, 0, 1, 0, 0, 0, 0, 0, 0})
	return err
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func fingerprint(value []byte) string {
	digest := sha256.Sum256(value)
	return fmt.Sprintf("%x", digest[:])
}
