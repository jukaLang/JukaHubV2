//go:build !linux

package main

// xboxboost_hub_other.go — the fast cluster and the thread step-back are the
// handheld's; off Linux they have nothing to hold or to move. The bookkeeping
// both share is xboxboost_hub.go (no build tag, so its tests run anywhere),
// and the pin's non-Linux answer is xboxboost_other.go's.
