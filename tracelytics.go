package tracelytics

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"runtime"
	"strings"
	"time"
)

type Config struct {
	APIKey      string
	Endpoint    string
	Environment string
	Release     string
	Enabled     bool
	Timeout     time.Duration
}

type Client struct {
	config     Config
	httpClient *http.Client
}

func New(cfg Config) *Client {
	if cfg.Endpoint == "" {
		cfg.Endpoint = "http://localhost:8080/api/v1/store"
	}
	if cfg.Environment == "" {
		cfg.Environment = "production"
	}
	if cfg.Release == "" {
		cfg.Release = "1.0.0"
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 2 * time.Second
	}

	return &Client{
		config: cfg,
		httpClient: &http.Client{
			Timeout: cfg.Timeout,
		},
	}
}

func (c *Client) CaptureException(err error, extraContext map[string]interface{}) string {
	return c.CaptureError(err, extraContext)
}

func (c *Client) CaptureError(err error, extraContext map[string]interface{}) string {
	if !c.config.Enabled || c.config.APIKey == "" || err == nil {
		return ""
	}

	frames := make([]map[string]interface{}, 0)
	pc := make([]uintptr, 32)
	n := runtime.Callers(2, pc)
	callers := runtime.CallersFrames(pc[:n])

	culprit := "main.go:1"
	for {
		frame, more := callers.Next()
		if !strings.Contains(frame.File, "runtime/") {
			fileShort := frame.File
			if parts := strings.Split(frame.File, "/"); len(parts) > 0 {
				fileShort = parts[len(parts)-1]
			}
			frames = append(frames, map[string]interface{}{
				"file":     fileShort,
				"abs_path": frame.File,
				"line":     frame.Line,
				"function": frame.Function,
			})
			if culprit == "main.go:1" {
				culprit = fmt.Sprintf("%s:%d", fileShort, frame.Line)
			}
		}
		if !more {
			break
		}
	}

	tags := map[string]interface{}{
		"platform":   "golang",
		"go_version": runtime.Version(),
	}

	requestContext := make(map[string]interface{})
	userContext := make(map[string]interface{})

	if extraContext != nil {
		if reqCtx, ok := extraContext["request_context"].(map[string]interface{}); ok {
			requestContext = reqCtx
			delete(extraContext, "request_context")
		}
		if usrCtx, ok := extraContext["user_context"].(map[string]interface{}); ok {
			userContext = usrCtx
			delete(extraContext, "user_context")
		}
		for k, v := range extraContext {
			tags[k] = v
		}
	}

	payload := map[string]interface{}{
		"title":           fmt.Sprintf("Error: %s", err.Error()),
		"culprit":         culprit,
		"severity":        "critical",
		"type":            "error",
		"environment":     c.config.Environment,
		"release":         c.config.Release,
		"timestamp":       time.Now().Format(time.RFC3339),
		"stacktrace":      map[string]interface{}{"frames": frames},
		"request_context": requestContext,
		"user_context":    userContext,
		"tags":           tags,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return ""
	}

	req, reqErr := http.NewRequest("POST", c.config.Endpoint, bytes.NewBuffer(body))
	if reqErr != nil {
		return ""
	}

	req.Header.Set("Authorization", "Bearer "+c.config.APIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tracelytics-SDK", "tracelytics-go/1.0.0")

	resp, respErr := c.httpClient.Do(req)
	if respErr != nil {
		return ""
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ""
	}

	var res map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&res); err == nil {
		if data, ok := res["data"].(map[string]interface{}); ok {
			if eventID, ok := data["event_id"].(string); ok {
				return eventID
			}
		}
		if eventID, ok := res["event_id"].(string); ok {
			return eventID
		}
	}
	return ""
}

func ExtractRequestContext(r *http.Request) map[string]interface{} {
	if r == nil {
		return nil
	}

	headers := make(map[string]string)
	for k, v := range r.Header {
		if strings.ToLower(k) == "authorization" || strings.ToLower(k) == "cookie" {
			continue
		}
		if len(v) > 0 {
			headers[k] = v[0]
		}
	}

	clientIP := r.Header.Get("X-Forwarded-For")
	if clientIP == "" {
		clientIP = r.Header.Get("X-Real-IP")
	}
	if clientIP == "" {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err == nil {
			clientIP = host
		} else {
			clientIP = r.RemoteAddr
		}
	}

	return map[string]interface{}{
		"url":        r.URL.String(),
		"method":     r.Method,
		"ip":         clientIP,
		"user_agent": r.UserAgent(),
		"headers":    headers,
	}
}

func HTTPMiddleware(client *Client) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					var err error
					if e, ok := rec.(error); ok {
						err = e
					} else {
						err = fmt.Errorf("%v", rec)
					}

					reqCtx := ExtractRequestContext(r)
					client.CaptureError(err, map[string]interface{}{
						"request_context": reqCtx,
					})

					panic(rec)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}
