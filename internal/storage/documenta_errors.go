package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
)

const documentaTokenOp = "token request"

type DocumentaStatusError struct {
	Op     string
	Status int
	Body   string
}

func (e *DocumentaStatusError) Error() string {
	return fmt.Sprintf("documenta: %s failed (%d): %s", e.Op, e.Status, e.Body)
}

func DocumentaErrorStatus(err error) int {
	var statusErr *DocumentaStatusError
	if errors.As(err, &statusErr) {
		if statusErr.Op == documentaTokenOp {
			return 0
		}
		return statusErr.Status
	}
	if errors.Is(err, ErrFileNotFound) {
		return http.StatusNotFound
	}
	return 0
}

func IsTransientDocumentaError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var statusErr *DocumentaStatusError
	if errors.As(err, &statusErr) {
		switch statusErr.Status {
		case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			return true
		}
		return false
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return false
	}
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var urlErr *url.Error
	var opErr *net.OpError
	return errors.As(err, &urlErr) || errors.As(err, &opErr)
}
