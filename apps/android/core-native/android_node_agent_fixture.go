//go:build xlb_android_test_callback

package main

/*
#include <stdlib.h>
*/
import "C"

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	agent "xlb/node-agent"
)

type androidNodeAgentFixtureRequest struct {
	NodeID                  string    `json:"node_id"`
	PeerID                  string    `json:"peer_id"`
	EntitlementID           string    `json:"entitlement_id"`
	RequestID               string    `json:"request_id"`
	Generation              int       `json:"generation"`
	DeviceID                string    `json:"device_id"`
	DeviceName              string    `json:"device_name"`
	DevicePublicKey         string    `json:"device_public_key"`
	DeviceKeyFingerprint    string    `json:"device_key_fingerprint"`
	DeviceBindingGeneration int       `json:"device_binding_generation"`
	SubscriptionID          string    `json:"subscription_id"`
	SubscriptionToken       string    `json:"subscription_token"`
	SubscriptionGeneration  int       `json:"subscription_generation"`
	PeerGeneration          int       `json:"peer_generation"`
	DeviceGeneration        int       `json:"device_generation"`
	ExpiresAt               time.Time `json:"expires_at"`
	Credential              string    `json:"credential"`
	StatePath               string    `json:"state_path"`
}

type androidNodeAgentFixtureResponse struct {
	Endpoint string `json:"endpoint"`
	CAPEM    string `json:"ca_pem"`
}

type androidFixtureEchoGate struct {
	entered     chan struct{}
	release     chan struct{}
	enteredOnce sync.Once
	releaseOnce sync.Once
}

var androidNodeAgentFixture struct {
	sync.Mutex
	server     *httptest.Server
	store      *agent.PeerStore
	dataPlane  *agent.DataPlane
	nodeID     string
	peerID     string
	generation int
	lastStatus int
	lastBody   string
	lastProto  string
	lastTLS    uint16
	kmsClient  *androidFixtureKMSClient
	echoGate   *androidFixtureEchoGate
	echoDials  int
}

type androidFixtureKMSClient struct {
	key        *ecdsa.PrivateKey
	signatures atomic.Int64
}

func (client *androidFixtureKMSClient) GetPublicKey(_ context.Context, keyID string) (agent.KMSPublicKey, error) {
	if client == nil || client.key == nil || keyID != "android-fixture-kms-key" {
		return agent.KMSPublicKey{}, agent.ErrInvalidKMSNodeTLSIdentity
	}
	der, err := x509.MarshalPKIXPublicKey(&client.key.PublicKey)
	if err != nil {
		return agent.KMSPublicKey{}, err
	}
	return agent.KMSPublicKey{
		DER: der, KeySpec: "ECC_NIST_P256", KeyUsage: "SIGN_VERIFY",
		SigningAlgorithms: []string{"ECDSA_SHA_256"},
	}, nil
}

func (client *androidFixtureKMSClient) Sign(_ context.Context, keyID string, digest []byte) ([]byte, error) {
	if client == nil || client.key == nil || keyID != "android-fixture-kms-key" || len(digest) != 32 {
		return nil, agent.ErrInvalidKMSNodeTLSIdentity
	}
	r, s, err := ecdsa.Sign(rand.Reader, client.key, digest)
	if err != nil {
		return nil, err
	}
	client.signatures.Add(1)
	return asn1.Marshal(struct{ R, S *big.Int }{R: r, S: s})
}

type androidFixtureNodeCertificateProvider struct {
	identity agent.NodeTLSIdentity
}

func (provider androidFixtureNodeCertificateProvider) LoadNodeTLSCertificate(
	_ context.Context, _ string,
) (agent.NodeTLSIdentity, error) {
	return provider.identity, nil
}

//export XlbStartAndroidNodeAgentFixture
func XlbStartAndroidNodeAgentFixture(requestJSON *C.char, requestLength C.int) *C.char {
	if requestJSON == nil || requestLength < 1 || requestLength > 32768 {
		return C.CString(`{"error":"fixture request is invalid"}`)
	}
	var request androidNodeAgentFixtureRequest
	if err := json.Unmarshal([]byte(C.GoStringN(requestJSON, requestLength)), &request); err != nil {
		return C.CString(`{"error":"fixture request is invalid"}`)
	}
	androidNodeAgentFixture.Lock()
	defer androidNodeAgentFixture.Unlock()
	if androidNodeAgentFixture.server != nil {
		return C.CString(`{"error":"fixture is already running"}`)
	}
	response, err := startAndroidNodeAgentFixture(request)
	if err != nil {
		return C.CString(`{"error":"fixture could not start"}`)
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		return C.CString(`{"error":"fixture response is invalid"}`)
	}
	return C.CString(string(encoded))
}

//export XlbStopAndroidNodeAgentFixture
func XlbStopAndroidNodeAgentFixture() {
	androidNodeAgentFixture.Lock()
	server := androidNodeAgentFixture.server
	gate := androidNodeAgentFixture.echoGate
	androidNodeAgentFixture.server = nil
	androidNodeAgentFixture.store = nil
	androidNodeAgentFixture.dataPlane = nil
	androidNodeAgentFixture.kmsClient = nil
	androidNodeAgentFixture.echoGate = nil
	androidNodeAgentFixture.Unlock()
	if gate != nil {
		gate.releaseOnce.Do(func() {
			close(gate.release)
		})
	}
	if server == nil {
		return
	}
	server.Close()
}

//export XlbAndroidNodeAgentFixtureStatus
func XlbAndroidNodeAgentFixtureStatus() *C.char {
	androidNodeAgentFixture.Lock()
	status := androidNodeAgentFixture.lastStatus
	body := androidNodeAgentFixture.lastBody
	protocol := androidNodeAgentFixture.lastProto
	tlsVersion := androidNodeAgentFixture.lastTLS
	store := androidNodeAgentFixture.store
	kmsClient := androidNodeAgentFixture.kmsClient
	echoDials := androidNodeAgentFixture.echoDials
	androidNodeAgentFixture.Unlock()
	activeSessions := 0
	if store != nil {
		if snapshot, err := store.RuntimeSnapshot(); err == nil {
			activeSessions = snapshot.ActiveSessions
		}
	}
	encoded, err := json.Marshal(map[string]any{
		"status":            status,
		"body":              body,
		"active_sessions":   activeSessions,
		"echo_target_dials": echoDials,
		"http_protocol":     protocol,
		"tls_version":       tlsVersion,
		"kms_signatures":    kmsClientSignatures(kmsClient),
	})
	if err != nil {
		return C.CString(`{"status":0,"body":""}`)
	}
	return C.CString(string(encoded))
}

//export XlbArmAndroidNodeAgentFixtureEchoGate
func XlbArmAndroidNodeAgentFixtureEchoGate() {
	androidNodeAgentFixture.Lock()
	if androidNodeAgentFixture.echoGate != nil {
		androidNodeAgentFixture.echoGate.releaseOnce.Do(func() {
			close(androidNodeAgentFixture.echoGate.release)
		})
	}
	androidNodeAgentFixture.echoGate = &androidFixtureEchoGate{
		entered: make(chan struct{}), release: make(chan struct{}),
	}
	androidNodeAgentFixture.echoDials = 0
	androidNodeAgentFixture.Unlock()
}

//export XlbAwaitAndroidNodeAgentFixtureEchoGate
func XlbAwaitAndroidNodeAgentFixtureEchoGate(timeoutMillis int64) C.int {
	androidNodeAgentFixture.Lock()
	gate := androidNodeAgentFixture.echoGate
	androidNodeAgentFixture.Unlock()
	if gate == nil || timeoutMillis < 0 {
		return 0
	}
	select {
	case <-gate.entered:
		return 1
	case <-time.After(time.Duration(timeoutMillis) * time.Millisecond):
		return 0
	}
}

//export XlbReleaseAndroidNodeAgentFixtureEchoGate
func XlbReleaseAndroidNodeAgentFixtureEchoGate() {
	androidNodeAgentFixture.Lock()
	gate := androidNodeAgentFixture.echoGate
	androidNodeAgentFixture.echoGate = nil
	androidNodeAgentFixture.Unlock()
	if gate != nil {
		gate.releaseOnce.Do(func() {
			close(gate.release)
		})
	}
}

//export XlbAndroidNodeAgentFixtureEchoTargetDialCount
func XlbAndroidNodeAgentFixtureEchoTargetDialCount() C.int {
	androidNodeAgentFixture.Lock()
	count := androidNodeAgentFixture.echoDials
	androidNodeAgentFixture.Unlock()
	return C.int(count)
}

//export XlbRevokeAndroidNodeAgentFixturePeer
func XlbRevokeAndroidNodeAgentFixturePeer() *C.char {
	androidNodeAgentFixture.Lock()
	dataPlane := androidNodeAgentFixture.dataPlane
	nodeID := androidNodeAgentFixture.nodeID
	peerID := androidNodeAgentFixture.peerID
	generation := androidNodeAgentFixture.generation
	androidNodeAgentFixture.Unlock()
	if dataPlane == nil || nodeID == "" || peerID == "" || generation < 1 {
		return C.CString(`{"error":"fixture peer is unavailable"}`)
	}
	receipt, err := dataPlane.RevokePeer(agent.RevokePeerRequest{
		NodeID: nodeID, PeerID: peerID, RequestID: "avd-revoke-" + time.Now().UTC().Format("20060102150405.000000000"),
		Generation: generation + 1,
	})
	if err != nil {
		return C.CString(`{"error":"fixture revocation failed"}`)
	}
	encoded, err := json.Marshal(receipt)
	if err != nil {
		return C.CString(`{"error":"fixture receipt is invalid"}`)
	}
	return C.CString(string(encoded))
}

func startAndroidNodeAgentFixture(request androidNodeAgentFixtureRequest) (androidNodeAgentFixtureResponse, error) {
	statePath := filepath.Clean(request.StatePath)
	if !filepath.IsAbs(request.StatePath) || filepath.Base(statePath) != "peer-store.json" ||
		!strings.HasPrefix(filepath.Base(filepath.Dir(statePath)), "isolated-node-agent-") ||
		request.NodeID == "" || request.PeerID == "" || request.DeviceID == "" ||
		request.DevicePublicKey == "" || request.DeviceKeyFingerprint == "" || request.RequestID == "" ||
		request.EntitlementID == "" || request.DeviceName == "" || request.Credential == "" ||
		request.Generation < 1 || request.PeerGeneration != request.Generation ||
		request.DeviceBindingGeneration < 1 || request.DeviceGeneration != request.DeviceBindingGeneration ||
		!request.ExpiresAt.After(time.Now()) {
		return androidNodeAgentFixtureResponse{}, errors.New("fixture peer identity is invalid")
	}
	store, err := agent.OpenPeerStore(statePath, request.NodeID, 1)
	if err != nil {
		return androidNodeAgentFixtureResponse{}, err
	}
	peerRequest := agent.EnsurePeerRequest{
		NodeID: request.NodeID, PeerID: request.PeerID, EntitlementID: request.EntitlementID,
		RequestID: request.RequestID, Generation: request.Generation, DeviceID: request.DeviceID,
		DeviceName: request.DeviceName, DevicePublicKey: request.DevicePublicKey,
		DeviceKeyFingerprint:    request.DeviceKeyFingerprint,
		DeviceBindingGeneration: request.DeviceBindingGeneration, PeerGeneration: request.PeerGeneration,
		DeviceGeneration: request.DeviceGeneration, SubscriptionID: request.SubscriptionID,
		SubscriptionToken: request.SubscriptionToken, SubscriptionGeneration: request.SubscriptionGeneration,
		ExpiresAt: request.ExpiresAt, Credential: request.Credential,
	}
	if _, err := store.EnsurePeer(peerRequest); err != nil {
		return androidNodeAgentFixtureResponse{}, err
	}
	dataPlane, err := agent.NewDataPlane(store, androidFixtureEchoTargetDialer{})
	if err != nil {
		return androidNodeAgentFixtureResponse{}, err
	}
	identity, caPEM, kmsClient, err := androidFixtureServerIdentity(request.NodeID)
	if err != nil {
		return androidNodeAgentFixtureResponse{}, err
	}
	serverConfig, err := agent.NewDataPlaneServerWithNodeTLSIdentity("127.0.0.1:0", identity.Certificate, dataPlane)
	if err != nil {
		return androidNodeAgentFixtureResponse{}, err
	}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		androidNodeAgentFixture.Lock()
		androidNodeAgentFixture.lastProto = request.Proto
		if request.TLS != nil {
			androidNodeAgentFixture.lastTLS = request.TLS.Version
		}
		androidNodeAgentFixture.Unlock()
		capture := &androidFixtureResponseWriter{ResponseWriter: writer}
		dataPlane.Handler().ServeHTTP(capture, request)
		androidNodeAgentFixture.Lock()
		androidNodeAgentFixture.lastStatus = capture.status
		androidNodeAgentFixture.lastBody = capture.body.String()
		androidNodeAgentFixture.Unlock()
	}))
	server.EnableHTTP2 = true
	server.Config.ConnContext = serverConfig.ConnContext
	server.Config.ConnState = serverConfig.ConnState
	server.TLS = serverConfig.TLSConfig
	server.StartTLS()
	listener, ok := server.Listener.Addr().(*net.TCPAddr)
	if !ok || listener.IP == nil || !listener.IP.IsLoopback() {
		server.Close()
		return androidNodeAgentFixtureResponse{}, errors.New("fixture listener is not loopback")
	}
	androidNodeAgentFixture.server = server
	androidNodeAgentFixture.store = store
	androidNodeAgentFixture.dataPlane = dataPlane
	androidNodeAgentFixture.kmsClient = kmsClient
	androidNodeAgentFixture.nodeID = request.NodeID
	androidNodeAgentFixture.peerID = request.PeerID
	androidNodeAgentFixture.generation = request.Generation
	androidNodeAgentFixture.lastStatus = 0
	androidNodeAgentFixture.lastBody = ""
	androidNodeAgentFixture.lastProto = ""
	androidNodeAgentFixture.lastTLS = 0
	androidNodeAgentFixture.echoDials = 0
	return androidNodeAgentFixtureResponse{
		Endpoint: "https://" + server.Listener.Addr().String(), CAPEM: caPEM,
	}, nil
}

type androidFixtureResponseWriter struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (writer *androidFixtureResponseWriter) WriteHeader(status int) {
	writer.status = status
	writer.ResponseWriter.WriteHeader(status)
}

func (writer *androidFixtureResponseWriter) Write(payload []byte) (int, error) {
	if writer.status == 0 {
		writer.status = http.StatusOK
	}
	if writer.status >= 400 && writer.body.Len() < 512 {
		remaining := 512 - writer.body.Len()
		if len(payload) > remaining {
			payload = payload[:remaining]
		}
		_, _ = writer.body.Write(payload)
	}
	return writer.ResponseWriter.Write(payload)
}

func (writer *androidFixtureResponseWriter) Flush() {
	if writer.status == 0 {
		writer.status = http.StatusOK
	}
	if flusher, ok := writer.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

type androidFixtureEchoTargetDialer struct{}

func (androidFixtureEchoTargetDialer) DialTarget(ctx context.Context, _ string, _ uint16) (net.Conn, error) {
	androidNodeAgentFixture.Lock()
	gate := androidNodeAgentFixture.echoGate
	androidNodeAgentFixture.echoDials++
	androidNodeAgentFixture.Unlock()
	if gate != nil {
		gate.enteredOnce.Do(func() {
			close(gate.entered)
		})
		select {
		case <-gate.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	client, server := net.Pipe()
	go func() {
		defer server.Close()
		_, _ = io.Copy(server, server)
	}()
	return client, nil
}

func androidFixtureServerIdentity(nodeID string) (agent.NodeTLSIdentity, string, *androidFixtureKMSClient, error) {
	rootKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return agent.NodeTLSIdentity{}, "", nil, err
	}
	now := time.Now()
	rootTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(11), Subject: pkix.Name{CommonName: "XLB Android isolated Agent test CA"},
		NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour), IsCA: true,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, rootTemplate, rootTemplate, &rootKey.PublicKey, rootKey)
	if err != nil {
		return agent.NodeTLSIdentity{}, "", nil, err
	}
	rootCertificate, err := x509.ParseCertificate(rootDER)
	if err != nil {
		return agent.NodeTLSIdentity{}, "", nil, err
	}
	serverKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return agent.NodeTLSIdentity{}, "", nil, err
	}
	serverTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(12), Subject: pkix.Name{CommonName: "XLB Android isolated Agent"},
		NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
	}
	serverDER, err := x509.CreateCertificate(rand.Reader, serverTemplate, rootCertificate, &serverKey.PublicKey, rootKey)
	if err != nil {
		return agent.NodeTLSIdentity{}, "", nil, err
	}
	certificate := tls.Certificate{Certificate: [][]byte{serverDER, rootDER}}
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: rootDER})
	clientCAs := x509.NewCertPool()
	clientCAs.AddCert(rootCertificate)
	kmsClient := &androidFixtureKMSClient{key: serverKey}
	source, err := agent.NewKMSNodeTLSIdentitySource(kmsClient,
		androidFixtureNodeCertificateProvider{identity: agent.NodeTLSIdentity{
			Certificate: certificate, ClientCAs: clientCAs,
		}}, map[string]string{nodeID: "android-fixture-kms-key"}, time.Second)
	if err != nil {
		return agent.NodeTLSIdentity{}, "", nil, err
	}
	identity, err := agent.LoadNodeTLSIdentity(context.Background(), nodeID, source)
	if err != nil {
		return agent.NodeTLSIdentity{}, "", nil, err
	}
	return identity, string(caPEM), kmsClient, nil
}

func kmsClientSignatures(client *androidFixtureKMSClient) int64 {
	if client == nil {
		return 0
	}
	return client.signatures.Load()
}
