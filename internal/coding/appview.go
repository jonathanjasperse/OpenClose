package coding

// WindowPicture is a picture of any window for a model that can see, and how
// much it was shrunk. It is empty when there is nothing to see. App control
// (internal/apps) uses it for windows the user allowed.
func WindowPicture(window uintptr) (string, float64) {
	img, err := pictureOf(window)
	if err != nil || blank(img) {
		return "", 0
	}
	return modelPicture(img)
}

// Attach sends a picture along with the next tool result.
func (l *Live) Attach(picture string) {
	l.mu.Lock()
	l.shot = picture
	l.mu.Unlock()
}
