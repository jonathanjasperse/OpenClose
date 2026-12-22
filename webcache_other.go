//go:build !windows && !darwin

package main

import "context"

// clearWebCache is only needed where the app is released.
func clearWebCache(context.Context) {}
