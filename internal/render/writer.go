package render

import "io"

// CheckedWriter lets a caller refuse approval when a report could not be shown.
type CheckedWriter struct {
	Writer io.Writer
	Err    error
}

func (w *CheckedWriter) Write(p []byte) (int, error) {
	if w.Err != nil {
		return 0, w.Err
	}
	n, err := w.Writer.Write(p)
	if err == nil && n != len(p) {
		err = io.ErrShortWrite
	}
	w.Err = err
	return n, err
}
