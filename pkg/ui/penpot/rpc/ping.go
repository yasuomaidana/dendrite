package rpc

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
)

// BaseURL is the Penpot of the environment, or the local one.
func BaseURL() string {
	return strings.TrimRight(cmp.Or(os.Getenv(BaseURLEnv), DefaultBaseURL), "/")
}

// Ping reports whether the Penpot of the environment answers at all. It needs no token. Any answer counts, except
// one of a proxy that says that the backend behind it does not answer.
func Ping(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, BaseURL(), nil)
	if err != nil {
		return fmt.Errorf("%s: %w", BaseURLEnv, err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return fmt.Errorf("%w: HTTP %d", ErrUnreachable, resp.StatusCode)
	}
	return nil
}
