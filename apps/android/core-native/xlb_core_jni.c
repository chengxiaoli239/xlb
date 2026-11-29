#include <jni.h>
#include <pthread.h>
#include <stdatomic.h>
#include "callbacks.h"
#ifdef XLB_ANDROID_TEST_SIGNER_CALLBACK
extern int XlbCompleteAndroidSignerHandshake(const char *, int);
extern char *XlbStartAndroidNodeAgentFixture(char *, int);
extern void XlbStopAndroidNodeAgentFixture(void);
extern char *XlbAndroidNodeAgentFixtureStatus(void);
extern char *XlbRevokeAndroidNodeAgentFixturePeer(void);
extern void XlbArmAndroidNodeAgentFixtureEchoGate(void);
extern int XlbAwaitAndroidNodeAgentFixtureEchoGate(long long);
extern void XlbReleaseAndroidNodeAgentFixtureEchoGate(void);
extern int XlbAndroidNodeAgentFixtureEchoTargetDialCount(void);
#endif
extern void XlbInit(char *, int (*)(int));
extern char *XlbLoad(char *, int);
extern char *XlbFirstRouteName(char *, int);
extern char *XlbStartTun(int);
extern void XlbStop(void);
extern void XlbFreeString(void *);
extern char *XlbCreateAndroidDeviceCertificate(char *, char *, char *, int, int, char *, int);
extern void XlbReleaseAndroidDeviceCertificate(void);
extern char *XlbStartAndroidProofBridge(char *, int, char *, int, char *, int, char *, int);
extern char *XlbLoadMemberBridgeProfile(char *, int, char *, int, char *, int);
extern void XlbStopAndroidProofBridge(void);
extern int XlbAndroidProofBridgeRunning(void);

static JavaVM *vm;
static jobject protector;
static pthread_mutex_t protector_mutex = PTHREAD_MUTEX_INITIALIZER;
static atomic_int vpn_tun_active = ATOMIC_VAR_INIT(0);
static jclass proof_bridge_diagnostic_class;
static pthread_mutex_t proof_bridge_diagnostic_mutex = PTHREAD_MUTEX_INITIALIZER;
static jobject digest_signer_callback;
static pthread_mutex_t digest_signer_mutex = PTHREAD_MUTEX_INITIALIZER;

static jint attach_current_thread(JavaVM *java_vm, JNIEnv **env) {
#ifdef __ANDROID__
    return (*java_vm)->AttachCurrentThread(java_vm, env, NULL);
#else
    return (*java_vm)->AttachCurrentThread(java_vm, (void **)env, NULL);
#endif
}

static int protect_socket(int fd) {
    JNIEnv *env = NULL;
    int detach = 0;
    if ((*vm)->GetEnv(vm, (void **)&env, JNI_VERSION_1_6) != JNI_OK) {
        if (attach_current_thread(vm, &env) != JNI_OK) return 0;
        detach = 1;
    }
    pthread_mutex_lock(&protector_mutex);
    jobject callback = protector == NULL ? NULL : (*env)->NewLocalRef(env, protector);
    pthread_mutex_unlock(&protector_mutex);
    if (callback == NULL) {
        if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
        if (detach) (*vm)->DetachCurrentThread(vm);
        return 0;
    }
    jclass cls = (*env)->GetObjectClass(env, callback);
    jmethodID method = cls == NULL ? NULL : (*env)->GetMethodID(env, cls, "protect", "(I)Z");
    jboolean result = method == NULL ? JNI_FALSE : (*env)->CallBooleanMethod(env, callback, method, fd);
    if ((*env)->ExceptionCheck(env)) {
        (*env)->ExceptionClear(env);
        result = JNI_FALSE;
    }
    if (cls != NULL) (*env)->DeleteLocalRef(env, cls);
    (*env)->DeleteLocalRef(env, callback);
    if (detach) (*vm)->DetachCurrentThread(vm);
    return result == JNI_TRUE;
}

int XlbAndroidProtectSocket(int fd) {
    if (atomic_load(&vpn_tun_active) == 0) return 1;
    if (vm == NULL) return 0;
    return protect_socket(fd);
}

static void set_proof_bridge_diagnostic_class(JNIEnv *env, jclass cls) {
    jclass replacement = cls == NULL ? NULL : (*env)->NewGlobalRef(env, cls);
    if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
    pthread_mutex_lock(&proof_bridge_diagnostic_mutex);
    if (proof_bridge_diagnostic_class != NULL) {
        (*env)->DeleteGlobalRef(env, proof_bridge_diagnostic_class);
    }
    proof_bridge_diagnostic_class = replacement;
    pthread_mutex_unlock(&proof_bridge_diagnostic_mutex);
}

static void clear_proof_bridge_diagnostic_class(JNIEnv *env) {
    pthread_mutex_lock(&proof_bridge_diagnostic_mutex);
    if (proof_bridge_diagnostic_class != NULL) {
        (*env)->DeleteGlobalRef(env, proof_bridge_diagnostic_class);
        proof_bridge_diagnostic_class = NULL;
    }
    pthread_mutex_unlock(&proof_bridge_diagnostic_mutex);
}

void XlbAndroidReportProofBridgeFailure(int stage) {
    if (vm == NULL) return;
    JNIEnv *env = NULL;
    int detach = 0;
    if ((*vm)->GetEnv(vm, (void **)&env, JNI_VERSION_1_6) != JNI_OK) {
        if (attach_current_thread(vm, &env) != JNI_OK) return;
        detach = 1;
    }
    pthread_mutex_lock(&proof_bridge_diagnostic_mutex);
    jclass callback_class = proof_bridge_diagnostic_class == NULL ? NULL
            : (jclass)(*env)->NewLocalRef(env, proof_bridge_diagnostic_class);
    pthread_mutex_unlock(&proof_bridge_diagnostic_mutex);
    if (callback_class != NULL) {
        jmethodID method = (*env)->GetStaticMethodID(env, callback_class,
                "reportNativeProofBridgeFailure", "(I)V");
        if (method != NULL) (*env)->CallStaticVoidMethod(env, callback_class, method, (jint)stage);
        if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
        (*env)->DeleteLocalRef(env, callback_class);
    } else if ((*env)->ExceptionCheck(env)) {
        (*env)->ExceptionClear(env);
    }
    if (detach) (*vm)->DetachCurrentThread(vm);
}

int xlb_install_java_signer(void *raw_env, void *raw_signer) {
    JNIEnv *env = (JNIEnv *)raw_env;
    jobject signer = (jobject)raw_signer;
    if (env == NULL || signer == NULL) return 0;

    pthread_mutex_lock(&digest_signer_mutex);
    if (digest_signer_callback != NULL) {
        pthread_mutex_unlock(&digest_signer_mutex);
        return 0;
    }
    digest_signer_callback = (*env)->NewGlobalRef(env, signer);
    int installed = digest_signer_callback != NULL && !(*env)->ExceptionCheck(env);
    if (!installed) {
        if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
        if (digest_signer_callback != NULL) (*env)->DeleteGlobalRef(env, digest_signer_callback);
        digest_signer_callback = NULL;
    }
    pthread_mutex_unlock(&digest_signer_mutex);
    return installed;
}

void xlb_clear_java_signer(void *raw_env) {
    JNIEnv *env = (JNIEnv *)raw_env;
    if (env == NULL) return;

    pthread_mutex_lock(&digest_signer_mutex);
    if (digest_signer_callback != NULL) (*env)->DeleteGlobalRef(env, digest_signer_callback);
    digest_signer_callback = NULL;
    pthread_mutex_unlock(&digest_signer_mutex);
}

int xlb_call_java_sign_digest(const unsigned char *digest, int digest_len,
        unsigned char *signature, int signature_capacity) {
    JNIEnv *env = NULL;
    int detach = 0;
    if (vm == NULL || digest == NULL || digest_len != 32 || signature == NULL || signature_capacity < 1) return -1;
    if ((*vm)->GetEnv(vm, (void **)&env, JNI_VERSION_1_6) != JNI_OK) {
        if (attach_current_thread(vm, &env) != JNI_OK) return -1;
        detach = 1;
    }

    pthread_mutex_lock(&digest_signer_mutex);
    jobject signer = digest_signer_callback == NULL ? NULL : (*env)->NewLocalRef(env, digest_signer_callback);
    jclass cls = signer == NULL ? NULL : (*env)->GetObjectClass(env, signer);
    jmethodID method = cls == NULL ? NULL : (*env)->GetMethodID(env, cls, "signDigest", "([B)[B");
    jbyteArray digest_array = (*env)->NewByteArray(env, digest_len);
    jbyteArray signed_array = NULL;
    if (signer == NULL || method == NULL || digest_array == NULL) goto failed;
    (*env)->SetByteArrayRegion(env, digest_array, 0, digest_len, (const jbyte *)digest);
    if ((*env)->ExceptionCheck(env)) goto failed;
    signed_array = (jbyteArray)(*env)->CallObjectMethod(env, signer, method, digest_array);
    if ((*env)->ExceptionCheck(env) || signed_array == NULL) goto failed;
    jsize signed_len = (*env)->GetArrayLength(env, signed_array);
    if (signed_len < 1 || signed_len > signature_capacity) goto failed;
    (*env)->GetByteArrayRegion(env, signed_array, 0, signed_len, (jbyte *)signature);
    if ((*env)->ExceptionCheck(env)) goto failed;
    (*env)->DeleteLocalRef(env, signed_array);
    (*env)->DeleteLocalRef(env, digest_array);
    (*env)->DeleteLocalRef(env, cls);
    (*env)->DeleteLocalRef(env, signer);
    pthread_mutex_unlock(&digest_signer_mutex);
    if (detach) (*vm)->DetachCurrentThread(vm);
    return (int)signed_len;

failed:
    if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
    if (signed_array != NULL) (*env)->DeleteLocalRef(env, signed_array);
    if (cls != NULL) (*env)->DeleteLocalRef(env, cls);
    if (digest_array != NULL) (*env)->DeleteLocalRef(env, digest_array);
    if (signer != NULL) (*env)->DeleteLocalRef(env, signer);
    pthread_mutex_unlock(&digest_signer_mutex);
    if (detach) (*vm)->DetachCurrentThread(vm);
    return -1;
}

#ifdef XLB_ANDROID_TEST_SIGNER_CALLBACK
JNIEXPORT jboolean JNICALL Java_com_xlb_vpn_data_DeviceProofJni_nativeCompleteTls13MtlsHandshake(
        JNIEnv *env, jclass cls, jobject signer, jbyteArray public_key) {
    (void)cls;
    if (signer == NULL || public_key == NULL
            || (*env)->GetArrayLength(env, public_key) < 1 || (*env)->GetArrayLength(env, public_key) > 256) {
        return JNI_FALSE;
    }

    (*env)->GetJavaVM(env, &vm);
    if (!xlb_install_java_signer(env, signer)) return JNI_FALSE;

    jbyte *public_key_bytes = (*env)->GetByteArrayElements(env, public_key, NULL);
    int valid = 0;
    if (public_key_bytes != NULL) {
        valid = XlbCompleteAndroidSignerHandshake((char *)public_key_bytes, (*env)->GetArrayLength(env, public_key));
    }
    if (public_key_bytes != NULL) {
        (*env)->ReleaseByteArrayElements(env, public_key, public_key_bytes, JNI_ABORT);
    }
    xlb_clear_java_signer(env);
    if ((*env)->ExceptionCheck(env)) {
        (*env)->ExceptionClear(env);
        return JNI_FALSE;
    }
    return valid == 1 ? JNI_TRUE : JNI_FALSE;
}

JNIEXPORT jstring JNICALL Java_com_xlb_vpn_data_DeviceProofJni_nativeStartNodeAgentFixture(
    JNIEnv *env, jclass type, jstring request_json) {
    (void)type;
#ifdef XLB_ANDROID_TEST_SIGNER_CALLBACK
    if (request_json == NULL) return (*env)->NewStringUTF(env, "{\"error\":\"fixture request is invalid\"}");
    const char *request_value = (*env)->GetStringUTFChars(env, request_json, NULL);
    if (request_value == NULL) return NULL;
    char *response_value = XlbStartAndroidNodeAgentFixture(
            (char *)request_value, (*env)->GetStringUTFLength(env, request_json));
    (*env)->ReleaseStringUTFChars(env, request_json, request_value);
    if (response_value == NULL) return (*env)->NewStringUTF(env, "{\"error\":\"fixture could not start\"}");
    jstring response = (*env)->NewStringUTF(env, response_value);
    XlbFreeString(response_value);
    return response;
#else
    (void)request_json;
    return (*env)->NewStringUTF(env, "{\"error\":\"fixture is unavailable\"}");
#endif
}

JNIEXPORT void JNICALL Java_com_xlb_vpn_data_DeviceProofJni_nativeStopNodeAgentFixture(
    JNIEnv *env, jclass type) {
    (void)env;
    (void)type;
#ifdef XLB_ANDROID_TEST_SIGNER_CALLBACK
    XlbStopAndroidNodeAgentFixture();
#endif
}

JNIEXPORT jstring JNICALL Java_com_xlb_vpn_data_DeviceProofJni_nativeNodeAgentFixtureStatus(
    JNIEnv *env, jclass type) {
    (void)type;
#ifdef XLB_ANDROID_TEST_SIGNER_CALLBACK
    char *status = XlbAndroidNodeAgentFixtureStatus();
    if (status == NULL) return (*env)->NewStringUTF(env, "{\"status\":0,\"body\":\"\"}");
    jstring response = (*env)->NewStringUTF(env, status);
    XlbFreeString(status);
    return response;
#else
    return (*env)->NewStringUTF(env, "{\"status\":0,\"body\":\"\"}");
#endif
}

JNIEXPORT jstring JNICALL Java_com_xlb_vpn_data_DeviceProofJni_nativeRevokeNodeAgentFixturePeer(
    JNIEnv *env, jclass type) {
    (void)type;
#ifdef XLB_ANDROID_TEST_SIGNER_CALLBACK
    char *receipt = XlbRevokeAndroidNodeAgentFixturePeer();
    if (receipt == NULL) return (*env)->NewStringUTF(env, "{\"error\":\"fixture revocation failed\"}");
    jstring response = (*env)->NewStringUTF(env, receipt);
    XlbFreeString(receipt);
    return response;
#else
    return (*env)->NewStringUTF(env, "{\"error\":\"fixture is unavailable\"}");
#endif
}

JNIEXPORT void JNICALL Java_com_xlb_vpn_data_DeviceProofJni_nativeArmNodeAgentFixtureEchoGate(
    JNIEnv *env, jclass type) {
    (void)env;
    (void)type;
#ifdef XLB_ANDROID_TEST_SIGNER_CALLBACK
    XlbArmAndroidNodeAgentFixtureEchoGate();
#endif
}

JNIEXPORT jboolean JNICALL Java_com_xlb_vpn_data_DeviceProofJni_nativeAwaitNodeAgentFixtureEchoGate(
    JNIEnv *env, jclass type, jlong timeout_millis) {
    (void)type;
#ifdef XLB_ANDROID_TEST_SIGNER_CALLBACK
    return XlbAwaitAndroidNodeAgentFixtureEchoGate((long long)timeout_millis) == 1 ? JNI_TRUE : JNI_FALSE;
#else
    (void)timeout_millis;
    return JNI_FALSE;
#endif
}

JNIEXPORT void JNICALL Java_com_xlb_vpn_data_DeviceProofJni_nativeReleaseNodeAgentFixtureEchoGate(
    JNIEnv *env, jclass type) {
    (void)env;
    (void)type;
#ifdef XLB_ANDROID_TEST_SIGNER_CALLBACK
    XlbReleaseAndroidNodeAgentFixtureEchoGate();
#endif
}

JNIEXPORT jint JNICALL Java_com_xlb_vpn_data_DeviceProofJni_nativeNodeAgentFixtureEchoTargetDialCount(
    JNIEnv *env, jclass type) {
    (void)env;
    (void)type;
#ifdef XLB_ANDROID_TEST_SIGNER_CALLBACK
    return (jint)XlbAndroidNodeAgentFixtureEchoTargetDialCount();
#else
    return 0;
#endif
}
#endif

JNIEXPORT void JNICALL Java_com_xlb_vpn_tunnel_MihomoCore_nativeInit(JNIEnv *env, jclass cls, jstring home, jobject callback) {
    (void)cls;
    atomic_store(&vpn_tun_active, 0);
    (*env)->GetJavaVM(env, &vm);
    pthread_mutex_lock(&protector_mutex);
    if (protector != NULL) (*env)->DeleteGlobalRef(env, protector);
    protector = (*env)->NewGlobalRef(env, callback);
    pthread_mutex_unlock(&protector_mutex);
    const char *value = (*env)->GetStringUTFChars(env, home, NULL);
    XlbInit((char *)value, protect_socket);
    (*env)->ReleaseStringUTFChars(env, home, value);
}

static jstring result_string(JNIEnv *env, char *result) {
    if (result == NULL) return NULL;
    jstring value = (*env)->NewStringUTF(env, result);
    XlbFreeString(result);
    return value;
}

JNIEXPORT jstring JNICALL Java_com_xlb_vpn_data_DeviceProofCertificate_nativeStartProofBridge(
        JNIEnv *env, jclass cls, jstring remote_url, jstring ca_bundle,
        jstring local_username, jstring local_password) {
    if (remote_url == NULL || ca_bundle == NULL || local_username == NULL || local_password == NULL) {
        return (*env)->NewStringUTF(env, "bridge configuration is required");
    }
    set_proof_bridge_diagnostic_class(env, cls);
    const char *remote_value = (*env)->GetStringUTFChars(env, remote_url, NULL);
    const char *ca_value = (*env)->GetStringUTFChars(env, ca_bundle, NULL);
    const char *username_value = (*env)->GetStringUTFChars(env, local_username, NULL);
    const char *password_value = (*env)->GetStringUTFChars(env, local_password, NULL);
    if (remote_value == NULL || ca_value == NULL || username_value == NULL || password_value == NULL) {
        if (remote_value != NULL) (*env)->ReleaseStringUTFChars(env, remote_url, remote_value);
        if (ca_value != NULL) (*env)->ReleaseStringUTFChars(env, ca_bundle, ca_value);
        if (username_value != NULL) (*env)->ReleaseStringUTFChars(env, local_username, username_value);
        if (password_value != NULL) (*env)->ReleaseStringUTFChars(env, local_password, password_value);
        if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
        return (*env)->NewStringUTF(env, "bridge configuration is unavailable");
    }
    char *failure = XlbStartAndroidProofBridge((char *)remote_value, (*env)->GetStringUTFLength(env, remote_url),
            (char *)ca_value, (*env)->GetStringUTFLength(env, ca_bundle),
            (char *)username_value, (*env)->GetStringUTFLength(env, local_username),
            (char *)password_value, (*env)->GetStringUTFLength(env, local_password));
    (*env)->ReleaseStringUTFChars(env, remote_url, remote_value);
    (*env)->ReleaseStringUTFChars(env, ca_bundle, ca_value);
    (*env)->ReleaseStringUTFChars(env, local_username, username_value);
    (*env)->ReleaseStringUTFChars(env, local_password, password_value);
    return result_string(env, failure);
}

JNIEXPORT jstring JNICALL Java_com_xlb_vpn_tunnel_MihomoCore_nativeLoadMemberBridgeProfile(
        JNIEnv *env, jclass cls, jstring profile, jstring local_username, jstring local_password) {
    (void)cls;
    if (profile == NULL || local_username == NULL || local_password == NULL) {
        return (*env)->NewStringUTF(env, "member bridge profile is unavailable");
    }
    const char *profile_value = (*env)->GetStringUTFChars(env, profile, NULL);
    const char *username_value = (*env)->GetStringUTFChars(env, local_username, NULL);
    const char *password_value = (*env)->GetStringUTFChars(env, local_password, NULL);
    if (profile_value == NULL || username_value == NULL || password_value == NULL) {
        if (profile_value != NULL) (*env)->ReleaseStringUTFChars(env, profile, profile_value);
        if (username_value != NULL) (*env)->ReleaseStringUTFChars(env, local_username, username_value);
        if (password_value != NULL) (*env)->ReleaseStringUTFChars(env, local_password, password_value);
        if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
        return (*env)->NewStringUTF(env, "member bridge profile is unavailable");
    }
    jsize profile_length = (*env)->GetStringUTFLength(env, profile);
    char *failure = XlbLoadMemberBridgeProfile((char *)profile_value, profile_length,
            (char *)username_value, (*env)->GetStringUTFLength(env, local_username),
            (char *)password_value, (*env)->GetStringUTFLength(env, local_password));
    (*env)->ReleaseStringUTFChars(env, profile, profile_value);
    (*env)->ReleaseStringUTFChars(env, local_username, username_value);
    (*env)->ReleaseStringUTFChars(env, local_password, password_value);
    return result_string(env, failure);
}

JNIEXPORT void JNICALL Java_com_xlb_vpn_data_DeviceProofCertificate_nativeStopProofBridge(
        JNIEnv *env, jclass cls) {
    (void)cls;
    XlbStopAndroidProofBridge();
    clear_proof_bridge_diagnostic_class(env);
}

JNIEXPORT jboolean JNICALL Java_com_xlb_vpn_data_DeviceProofCertificate_nativeProofBridgeRunning(
        JNIEnv *env, jclass cls) {
    (void)env;
    (void)cls;
    return XlbAndroidProofBridgeRunning() == 1 ? JNI_TRUE : JNI_FALSE;
}

JNIEXPORT jstring JNICALL Java_com_xlb_vpn_data_DeviceProofCertificate_nativeCreateDeviceCertificate(
        JNIEnv *env, jclass cls, jstring node_id, jstring peer_id, jstring device_id,
        jint peer_generation, jint device_generation, jbyteArray public_key, jobject signer) {
    (void)cls;
    if (node_id == NULL || peer_id == NULL || device_id == NULL || public_key == NULL || signer == NULL ||
            peer_generation < 1 || device_generation < 1) return NULL;
    jsize public_key_length = (*env)->GetArrayLength(env, public_key);
    if (public_key_length < 1 || public_key_length > 256) return NULL;

    (*env)->GetJavaVM(env, &vm);
    if (!xlb_install_java_signer(env, signer)) return NULL;
    const char *node_value = (*env)->GetStringUTFChars(env, node_id, NULL);
    const char *peer_value = (*env)->GetStringUTFChars(env, peer_id, NULL);
    const char *device_value = (*env)->GetStringUTFChars(env, device_id, NULL);
    jbyte *public_value = (*env)->GetByteArrayElements(env, public_key, NULL);
    jstring result = NULL;

    if (node_value != NULL && peer_value != NULL && device_value != NULL && public_value != NULL) {
        char *encoded = XlbCreateAndroidDeviceCertificate((char *)node_value, (char *)peer_value,
                (char *)device_value, peer_generation, device_generation,
                (char *)public_value, public_key_length);
        result = result_string(env, encoded);
    }
    if (node_value != NULL) (*env)->ReleaseStringUTFChars(env, node_id, node_value);
    if (peer_value != NULL) (*env)->ReleaseStringUTFChars(env, peer_id, peer_value);
    if (device_value != NULL) (*env)->ReleaseStringUTFChars(env, device_id, device_value);
    if (public_value != NULL) (*env)->ReleaseByteArrayElements(env, public_key, public_value, JNI_ABORT);

    if (result == NULL || (*env)->ExceptionCheck(env)) {
        if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
        XlbReleaseAndroidDeviceCertificate();
        xlb_clear_java_signer(env);
        return NULL;
    }
    return result;
}

JNIEXPORT void JNICALL Java_com_xlb_vpn_data_DeviceProofCertificate_nativeReleaseDeviceCertificate(
        JNIEnv *env, jclass cls) {
    (void)cls;
    XlbReleaseAndroidDeviceCertificate();
    xlb_clear_java_signer(env);
}

JNIEXPORT jstring JNICALL Java_com_xlb_vpn_tunnel_MihomoCore_nativeLoad(JNIEnv *env, jclass cls, jbyteArray profile) {
    (void)cls;
    jbyte *value = (*env)->GetByteArrayElements(env, profile, NULL);
    char *result = XlbLoad((char *)value, (*env)->GetArrayLength(env, profile));
    (*env)->ReleaseByteArrayElements(env, profile, value, JNI_ABORT);
    return result_string(env, result);
}

JNIEXPORT jstring JNICALL Java_com_xlb_vpn_tunnel_MihomoCore_nativeFirstRouteName(JNIEnv *env, jclass cls, jbyteArray profile) {
	(void)cls;
	jbyte *value = (*env)->GetByteArrayElements(env, profile, NULL);
	char *result = XlbFirstRouteName((char *)value, (*env)->GetArrayLength(env, profile));
	(*env)->ReleaseByteArrayElements(env, profile, value, JNI_ABORT);
	return result_string(env, result);
}

JNIEXPORT jstring JNICALL Java_com_xlb_vpn_tunnel_MihomoCore_nativeStartTun(JNIEnv *env, jclass cls, jint fd) {
    (void)cls;
    atomic_store(&vpn_tun_active, 1);
    jstring failure = result_string(env, XlbStartTun(fd));
    if (failure != NULL) atomic_store(&vpn_tun_active, 0);
    return failure;
}

JNIEXPORT void JNICALL Java_com_xlb_vpn_tunnel_MihomoCore_nativeStop(JNIEnv *env, jclass cls) {
    (void)cls;
    XlbStop();
    atomic_store(&vpn_tun_active, 0);
    pthread_mutex_lock(&protector_mutex);
    if (protector != NULL) {
        (*env)->DeleteGlobalRef(env, protector);
        protector = NULL;
    }
    pthread_mutex_unlock(&protector_mutex);
}
