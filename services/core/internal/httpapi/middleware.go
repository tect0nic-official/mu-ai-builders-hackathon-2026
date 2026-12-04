package httpapi

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

var reqIDRe = regexp.MustCompile(`^[A-Za-z0-9._-]{8,64}$`)

type recorder struct {
	http.ResponseWriter
	code int
}

func (r *recorder) WriteHeader(c int) {
	if r.code == 0 {
		r.code = c
	}
	r.ResponseWriter.WriteHeader(c)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.code == 0 {
		r.code = 200
	}
	return r.ResponseWriter.Write(b)
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *server) middleware(next http.Handler) http.Handler {
	tracer := otel.Tracer("cha-bagan/http")
	prop := propagation.TraceContext{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		h.Set("Cache-Control", "no-store")
		h.Set("X-Instance-Id", s.o.Instance)
		id := r.Header.Get("X-Request-Id")
		if !reqIDRe.MatchString(id) {
			id = newID()
		}
		h.Set("X-Request-Id", id)
		if origin := r.Header.Get("Origin"); origin != "" && s.origins[origin] {
			h.Set("Access-Control-Allow-Origin", origin)
			h.Add("Vary", "Origin")
			h.Set("Access-Control-Allow-Headers", "Content-Type, Idempotency-Key, X-Actor, X-Role, X-Request-Id, traceparent")
			h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, OPTIONS")
			h.Set("Access-Control-Expose-Headers", "X-Request-Id, X-Instance-Id")
			h.Set("Access-Control-Max-Age", "600")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		ctx := prop.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
		ctx, span := tracer.Start(ctx, r.Method+" "+r.URL.Path, trace.WithSpanKind(trace.SpanKindServer))
		defer span.End()
		prop.Inject(ctx, propagation.HeaderCarrier(h))
		req := r.WithContext(ctx)
		if req.Body != nil {
			req.Body = http.MaxBytesReader(w, req.Body, maxBody)
		}
		rec := &recorder{ResponseWriter: w}
		func() {
			defer func() {
				if p := recover(); p != nil {
					s.o.Log.ErrorContext(ctx, "panic", "panic", p)
					if rec.code == 0 {
						writeJSON(rec, 500, errBody{Error: "INTERNAL", Message: "internal error"})
					}
				}
			}()
			next.ServeHTTP(rec, req)
		}()
		if rec.code == 0 {
			rec.code = 200
		}
		route := "unmatched"
		if p := req.Pattern; p != "" {
			route = p
			if _, path, ok := strings.Cut(p, " "); ok {
				route = path
			}
		}
		code := strconv.Itoa(rec.code)
		span.SetName(req.Method + " " + route)
		span.SetAttributes(attribute.String("http.request.method", req.Method), attribute.String("http.route", route), attribute.Int("http.response.status_code", rec.code), attribute.String("request.id", id))
		if rec.code >= 500 {
			span.SetStatus(codes.Error, "server error")
		}
		m := s.o.Metrics
		m.HTTPTotal.WithLabelValues(s.o.Instance, route, req.Method, code).Inc()
		m.HTTPLatency.WithLabelValues(s.o.Instance, route, req.Method, code).Observe(time.Since(start).Seconds())
		if route != "/metrics" && route != "/healthz" {
			s.o.Log.InfoContext(ctx, "http", "method", req.Method, "route", route, "status", rec.code, "ms", time.Since(start).Milliseconds(), "request_id", id)
		}
	})
}
