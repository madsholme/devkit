package main

import (
	"bytes"
	"context"
	"net/http"
	"time"
)

func sendLogSnapshot(w http.ResponseWriter, r *http.Request, id string) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	var out bytes.Buffer
	writer := &previewLogWriter{out: &out, remaining: 4 << 20, cancel: cancel}
	cmd := newDashboardCommand(ctx, logsCommand(id, false)...)
	cmd.Stdout, cmd.Stderr = writer, writer
	err := cmd.Run()
	switch {
	case writer.overflow:
		sendError(w, http.StatusBadGateway, "Log snapshot exceeds 4 MiB.")
	case ctx.Err() != nil:
		sendError(w, http.StatusGatewayTimeout, "Reading logs timed out.")
	case err != nil:
		sendError(w, http.StatusBadGateway, "Cannot read container logs. Refresh the inventory.")
	case !signedIn(r):
		sendError(w, http.StatusUnauthorized, "Sign in first.")
	default:
		send(w, http.StatusOK, out.Bytes(), "text/plain; charset=utf-8", "no-store")
	}
}

// Hand off bounded chunks, even for an indefinitely long unterminated line.
// Backpressure reaches Docker without blocking cancellation of cmd.Wait.
type followOutput struct {
	ctx    context.Context
	chunks chan []byte
}

func (out *followOutput) Write(p []byte) (int, error) {
	select {
	case out.chunks <- bytes.Clone(p):
		return len(p), nil
	case <-out.ctx.Done():
		return 0, out.ctx.Err()
	}
}

// With --timestamps, Docker prefixes application stderr with an RFC3339
// timestamp. Unframed stderr may be a daemon error. Keep it bounded and
// private until the command succeeds or a timestamped log stream starts.
type followStderr struct {
	out       *followOutput
	cancel    context.CancelFunc
	pending   bytes.Buffer
	streaming bool
}

func (s *followStderr) Write(p []byte) (int, error) {
	if s.streaming {
		return s.out.Write(p)
	}
	if s.pending.Len()+len(p) > 64<<10 {
		s.cancel()
		return 0, fail("Unrecognized Docker log stream.")
	}
	s.pending.Write(p)
	stamp, _, ok := bytes.Cut(s.pending.Bytes(), []byte(" "))
	if !ok {
		return len(p), nil
	}
	if _, err := time.Parse(time.RFC3339Nano, string(stamp)); err != nil {
		return len(p), nil
	}
	s.streaming = true
	_, err := s.out.Write(s.pending.Bytes())
	s.pending.Reset()
	return len(p), err
}

func stream(w http.ResponseWriter, r *http.Request, id string) {
	// The handler authenticated this cookie before lookup. Stop at its exact
	// expiry even if the container is completely quiet between password checks.
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || !signedIn(r) {
		sendError(w, http.StatusUnauthorized, "Sign in first.")
		return
	}
	deadline := time.Now().Add(15 * time.Minute)
	if expiry := sessionExpiry(cookie.Value); expiry.Before(deadline) {
		deadline = expiry
	}
	ctx, cancel := context.WithDeadline(r.Context(), deadline)
	out := &followOutput{ctx: ctx, chunks: make(chan []byte)}
	cmd := newDashboardCommand(ctx, logsCommand(id, true)...)
	stderr := &followStderr{out: out, cancel: cancel}
	cmd.Stdout, cmd.Stderr = out, stderr
	done := make(chan error, 1)
	go func() {
		err := cmd.Run()
		if err == nil && stderr.pending.Len() > 0 {
			_, err = out.Write(stderr.pending.Bytes())
		}
		done <- err
		close(done)
	}()
	defer func() { cancel(); <-done }()
	check := time.NewTicker(time.Minute)
	defer check.Stop()
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")

	started := false
	for {
		select {
		case <-ctx.Done():
			if !started {
				sendError(w, http.StatusBadGateway, "Container log stream ended.")
			}
			return
		case <-check.C:
			if !signedIn(r) {
				if !started {
					sendError(w, http.StatusUnauthorized, "Sign in first.")
				}
				return
			}
		case err := <-done:
			if !started && (err != nil || ctx.Err() != nil) {
				sendError(w, http.StatusBadGateway, "Cannot follow container logs. Refresh the inventory.")
			}
			return
		case chunk := <-out.chunks:
			if ctx.Err() != nil {
				continue
			}
			started = true
			writeDeadline := time.Now().Add(5 * time.Second)
			if deadline.Before(writeDeadline) {
				writeDeadline = deadline
			}
			rc.SetWriteDeadline(writeDeadline)
			if _, err := w.Write(chunk); err != nil || rc.Flush() != nil {
				return
			}
			rc.SetWriteDeadline(time.Time{})
		}
	}
}
