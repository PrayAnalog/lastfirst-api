package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"ytreverse/internal/youtube"
)

const maxLoggedField = 256

type requestLogKey struct{}

type requestLog struct {
	playlistID   string
	youtubeCalls atomic.Int64
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) ReadFrom(r io.Reader) (int64, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return io.Copy(w.ResponseWriter, r)
}

func (w *statusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &requestLog{}
		sw := &statusWriter{ResponseWriter: w}
		ctx := context.WithValue(r.Context(), requestLogKey{}, rec)
		next.ServeHTTP(sw, r.WithContext(youtube.WithCallCounter(ctx, &rec.youtubeCalls)))

		status := sw.status
		if status == 0 {
			status = http.StatusOK
		}
		attrs := []any{
			"method", clip(r.Method),
			"path", clip(r.URL.Path),
			"status", status,
			"duration_ms", float64(time.Since(start).Microseconds()) / 1000,
			"ip", maskIP(clientIP(r)),
		}
		if rec.playlistID != "" {
			attrs = append(attrs, "playlist_id", clip(rec.playlistID))
		}
		if n := rec.youtubeCalls.Load(); n > 0 {
			attrs = append(attrs, "youtube_calls", n)
		}
		slog.Info("request", attrs...)
	})
}

func setPlaylistID(r *http.Request, id string) {
	if rec, ok := r.Context().Value(requestLogKey{}).(*requestLog); ok {
		rec.playlistID = id
	}
}

func clip(s string) string {
	if len(s) <= maxLoggedField {
		return s
	}
	n := maxLoggedField
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func maskIP(s string) string {
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return ""
	}
	addr = addr.Unmap()
	bits := 24
	if addr.Is6() {
		bits = 48
	}
	prefix, _ := addr.Prefix(bits)
	return prefix.Addr().String()
}
