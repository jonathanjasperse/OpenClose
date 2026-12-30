//go:build !windows

package main

import (
	"context"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"
)

func dropPoint(x, y int) (int, int) { return x, y }

// placeWindow puts the window's title bar under the mouse.
func placeWindow(ctx context.Context, x, y int) {
	wr.WindowSetPosition(ctx, max(0, x-150), max(0, y-20))
}
