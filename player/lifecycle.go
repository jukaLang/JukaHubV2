package main

import (
	"context"
	"sync"
)

// lifecycle.go — explicit startup/shutdown tracking for background work.
//
// appCtx is cancelled when the app shuts down. Background goroutines should
// select on appCtx.Done() so they stop promptly, and register themselves with
// appWG so shutdown can wait for them. New code must use startBackground
// instead of a bare `go func()`.

var (
	appCtx    context.Context = context.Background()
	appCancel context.CancelFunc
	appWG     sync.WaitGroup
)

// appLifecycleInit creates the app context. Call once early in main().
func init() {
	appLifecycleInit()
}

func appLifecycleInit() {
	appCtx, appCancel = context.WithCancel(context.Background())
}

// appLifecycleShutdown cancels the app context and waits for tracked
// background goroutines to finish.
func appLifecycleShutdown() {
	if appCancel != nil {
		appCancel()
	}
	appWG.Wait()
}

// startBackground runs fn in a tracked goroutine. fn must return when
// appCtx is cancelled.
func startBackground(name string, fn func(context.Context)) {
	appWG.Add(1)
	go func() {
		defer appWG.Done()
		fn(appCtx)
	}()
}

// appContextDone returns the app context's Done channel.
func appContextDone() <-chan struct{} {
	if appCtx == nil {
		return nil
	}
	return appCtx.Done()
}
