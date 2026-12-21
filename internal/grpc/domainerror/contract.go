//go:generate go tool mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}_test
package domainerror

import "context"

type logger interface {
	ErrorContext(ctx context.Context, msg string, args ...any)
}
