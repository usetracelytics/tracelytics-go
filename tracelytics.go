package tracelytics

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"time"
)

type Config struct {
	DSN         string
	Endpoint    string
	Environment string
	Release     string
	Enabled     bool
}

type Client struct {
	config Config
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
	return &Client{config: cfg}
}

func (c *Client) CaptureError(err error, extra map[string]interface{}) string {
	if !c.config.Enabled || c.config.DSN == "" || err == nil {
		return ""
	}

	frames := make([]map[string]interface{}, 0)
	pc := make([]uintptr, 10)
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

	payload := map[string]interface{}{
		"title":       fmt.Sprintf("Error: %s", err.Error()),
		"culprit":     culprit,
		"severity":    "critical",
		"type":        "error",
		"environment": c.config.Environment,
		"release":     c.config.Release,
		"timestamp":   time.Now().Format(time.RFC3339),
		"stacktrace":  map[string]interface{}{"frames": frames},
		"tags":        map[string]interface{}{"platform": "golang", "go_version": runtime.Version()},
	}

	body, _ := json.Marshal(payload)
	req, reqErr := http.NewRequest("POST", c.config.Endpoint, bytes.NewBuffer(body))
	if reqErr != nil {
		return ""
	}

	req.Header.Set("Authorization", "Bearer "+c.config.DSN)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Tracelytics-SDK", "tracelytics-go/1.0.0")

	client := &http.Client{Timeout: 2 * time.Second}
	resp, respErr := client.Do(req)
	if respErr != nil || resp.StatusCode != http.StatusCreated {
		return ""
	}
	defer resp.Body.Close()

	var res map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&res)
	if data, ok := res["data"].(map[string]interface{}); ok {
		if eventID, ok := data["event_id"].(string); ok {
			return eventID
		}
	}
	return ""
}
