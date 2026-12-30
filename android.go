package main

// The Android tools coding mode builds and tries apps with: Settings installs
// and removes them through here. Neither the AI nor the phone can.

import (
	"errors"
	"sync/atomic"

	"openclose/internal/android"
	"openclose/internal/coding"
	"openclose/internal/download"
)

// AndroidStatus is what Settings shows about the Android tools.
type AndroidStatus struct {
	android.Status
	// Installing says that they are being downloaded or unpacked.
	Installing bool `json:"installing"`
}

// unpackingAndroid is on from when the user presses Install until everything
// is in place, so also after the download.
var unpackingAndroid atomic.Bool

func (a *App) AndroidStatus() AndroidStatus {
	return AndroidStatus{android.Now(), unpackingAndroid.Load()}
}

// AndroidLicense gets the license Google gives its Android tools out under.
func (a *App) AndroidLicense() (string, error) { return android.License(a.ctx) }

// InstallAndroid downloads the tools that aren't here yet. license is the text
// the user has just read and accepted, or "" when they did so before.
func (a *App) InstallAndroid(license string) error {
	if !android.Supported() {
		return errors.New("Android app testing works only on Windows for now.")
	}
	if license == "" && !android.Accepted() {
		return errors.New("Read and accept Google's license first.")
	}
	if err := enoughDisk(android.Room()); err != nil {
		return err
	}
	if !unpackingAndroid.CompareAndSwap(false, true) {
		return errors.New("The Android tools are being installed already.")
	}
	if license != "" {
		if err := android.Accept(license); err != nil {
			unpackingAndroid.Store(false)
			return err
		}
	}
	err := a.downloads.Start(android.ID, android.Downloads(), func(err error) {
		if err == nil {
			err = android.Install()
			if err != nil {
				a.downloads.OnEvent(download.Progress{ID: android.ID, State: "error", Error: err.Error()})
			}
		}
		unpackingAndroid.Store(false)
		a.emit("android", a.AndroidStatus())
	})
	if err != nil {
		unpackingAndroid.Store(false)
	}
	return err
}

// RemoveAndroid deletes the tools OpenClose downloaded, and the phone made with
// them. Android Studio and its tools are left alone.
func (a *App) RemoveAndroid() error {
	if unpackingAndroid.Load() {
		return errors.New("The Android tools are being installed. Cancel that first.")
	}
	if err := errors.Join(coding.ForgetAndroid(), android.Remove()); err != nil {
		return errors.New("Some of the Android tools are in use. Wait until the AI has finished its replies, stop the apps it left running, and try again.")
	}
	return nil
}
