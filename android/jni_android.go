package main

/*
#include <jni.h>
#include <stdlib.h>
static const char *chars(JNIEnv *env, jstring s) { return (*env)->GetStringUTFChars(env, s, NULL); }
static void release(JNIEnv *env, jstring s, const char *p) { (*env)->ReleaseStringUTFChars(env, s, p); }
static jstring result(JNIEnv *env, const char *p) { return (*env)->NewStringUTF(env, p); }
*/
import "C"

import (
	"encoding/json"
	"unsafe"

	// App UIDs cannot use netlink to enumerate interfaces on recent Android.
	_ "tailscale.com/feature/androidbin"
)

//export Java_dev_firstlightui_plugins_tailnet_TailnetNative_call
func Java_dev_firstlightui_plugins_tailnet_TailnetNative_call(env *C.JNIEnv, _ C.jobject, action, dir, host, key C.jstring) C.jstring {
	read := func(s C.jstring) string {
		p := C.chars(env, s)
		defer C.release(env, s, p)
		return C.GoString(p)
	}
	data, _ := json.Marshal(request(read(action), read(dir), read(host), read(key)))
	p := C.CString(string(data))
	defer C.free(unsafe.Pointer(p))
	return C.result(env, p)
}
