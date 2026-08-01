package middleware

import (
	"fmt"

	"github.com/gofiber/fiber/v3"
	"github.com/tracelytics/tracelytics-go"
)

func NewFiberMiddleware(client *tracelytics.Client) fiber.Handler {
	return func(c fiber.Ctx) error {
		defer func() {
			if r := recover(); r != nil {
				err, ok := r.(error)
				if !ok {
					err = fmt.Errorf("%v", r)
				}
				client.CaptureError(err, map[string]interface{}{
					"url":    c.OriginalURL(),
					"method": c.Method(),
					"ip":     c.IP(),
				})
				panic(r) // Re-panic to allow Fiber to render error page
			}
		}()
		return c.Next()
	}
}
