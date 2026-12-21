//go:generate go tool mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}_test
package ratelimit

import "context"

type logger interface {
	WarnContext(ctx context.Context, msg string, args ...any)
}
