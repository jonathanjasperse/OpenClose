//go:build windows

package main

import (
	"context"
	"reflect"
	"sync"
	"time"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"golang.org/x/sys/windows"
)

// clearWebCache drops the copies of pages, scripts and styles the web view
// kept. Many projects take turns at one address, such as localhost:8000, and
// the simple servers they run on let a browser keep a page for hours, so the
// side panel would show the last project instead of the one running now.
// Cookies and what pages stored themselves stay.
//
// Wails has no call for this, so it is asked of WebView2 itself. The web view
// is a private field of Wails', whose version go.mod pins. If a later version
// moves it, nothing is cleared, and TestWebCacheIsReachable says so.
func clearWebCache(ctx context.Context) {
	defer func() { _ = recover() }() // an old page is better than none
	front := reflect.ValueOf(ctx.Value("frontend"))
	if front.Kind() != reflect.Pointer || front.IsNil() {
		return
	}
	web, _ := privateField(front.Elem(), "chromium").(*edge.Chromium)
	window, _ := privateField(front.Elem(), "mainWindow").(interface{ Invoke(func()) bool })
	if web == nil || window == nil {
		return
	}
	cacheOnce.Do(newCacheCleared)
	cacheMu.Lock()
	defer cacheMu.Unlock()
	select {
	case <-cacheDone: // an answer that came too late last time
	default:
	}
	// WebView2 only listens to the thread its window runs on.
	window.Invoke(func() {
		view := web.GetICoreWebView2_3()
		if view == nil {
			cacheAnswered()
			return
		}
		defer view.Release()
		method, _ := windows.UTF16PtrFromString("Network.clearBrowserCache")
		params, _ := windows.UTF16PtrFromString("{}")
		vtbl := *(**[callDevTools + 1]edge.ComProc)(unsafe.Pointer(view))
		if hr, _, _ := vtbl[callDevTools].Call(uintptr(unsafe.Pointer(view)), uintptr(unsafe.Pointer(method)),
			uintptr(unsafe.Pointer(params)), uintptr(unsafe.Pointer(cacheCleared))); hr != 0 {
			cacheAnswered()
		}
	})
	select {
	case <-cacheDone:
	case <-time.After(2 * time.Second):
	}
}

// callDevTools is the place of CallDevToolsProtocolMethod in ICoreWebView2,
// which never changes: WebView2 only adds new interfaces.
const callDevTools = 36

// handler is the object WebView2 calls when it is done. There is one for as
// long as the app runs, so it isn't counted.
type handler struct{ vtbl *[4]uintptr }

var (
	cacheOnce    sync.Once
	cacheMu      sync.Mutex
	cacheDone    = make(chan struct{}, 1)
	cacheCleared *handler
)

func newCacheCleared() {
	one := windows.NewCallback(func(this uintptr) uintptr { return 1 })
	cacheCleared = &handler{&[4]uintptr{
		windows.NewCallback(func(this, id uintptr, out *uintptr) uintptr { *out = this; return 0 }),
		one, one,
		windows.NewCallback(func(this, code, result uintptr) uintptr { cacheAnswered(); return 0 }),
	}}
}

func cacheAnswered() {
	select {
	case cacheDone <- struct{}{}:
	default:
	}
}

// privateField reads a field another package keeps to itself, or gives nil.
func privateField(v reflect.Value, name string) any {
	f := v.FieldByName(name)
	if !f.IsValid() || !f.CanAddr() {
		return nil
	}
	return reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().Interface()
}
