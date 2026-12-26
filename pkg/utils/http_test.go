package utils

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSendRequestRejectsUntrustedCertificate(t *testing.T) {
	reached := false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer srv.Close()

	_, err := SendRequest(context.Background(), &Request{Method: MethodPost, URL: srv.URL, Body: new(bytes.Buffer)})
	if err == nil || reached {
		t.Errorf("err = %v, server reached = %v; want the self-signed certificate to be refused", err, reached)
	}
}
