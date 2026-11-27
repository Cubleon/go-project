package handler

import (
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/go-chi/chi/v5/middleware"
)

func requestLoggingMiddleware(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ctx := r.Context()
			id := middleware.GetReqID(ctx)
			w.Header().Set(middleware.RequestIDHeader, id)
			writer := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			defer func() {
				status := writer.Status()
				if status == 0 {
					status = http.StatusOK
				}
				logger.InfoContext(ctx, "HTTP request",
					slog.String("method", r.Method),
					slog.String("path", r.URL.Path),
					slog.Int("status", status),
					slog.Duration("duration", time.Since(start)),
					slog.String("request_id", id),
				)
			}()
			next.ServeHTTP(writer, r)
		})
	}
}

func recoveryMiddleware(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if recovered := recover(); recovered != nil {
					if recovered == http.ErrAbortHandler {
						panic(recovered)
					}
					logger.ErrorContext(r.Context(), "HTTP handler panic",
						slog.String("request_id", middleware.GetReqID(r.Context())),
						slog.Any("panic", recovered),
						slog.String("stack", string(debug.Stack())),
					)
					if writer, ok := w.(middleware.WrapResponseWriter); ok && writer.Status() != 0 {
						panic(http.ErrAbortHandler) // The response has already started.
					}
					w.Header().Del("Content-Length")
					writeInternalError(w)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}
