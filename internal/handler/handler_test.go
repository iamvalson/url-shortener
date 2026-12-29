package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCreateLinkRejectsBadInput(t *testing.T) {
	handler := CreateLink(nil)

	tests := []struct {
		name string
		body string
	}{
		{"not json", `not json`},
		{"empty object", `{}`},
		{"not a url", `{"url":"hello"}`},
		{"url is a number", `{"url":123}`},
	}

	for _, tc := range tests {
		req := httptest.NewRequest(http.MethodPost, "/links", strings.NewReader(tc.body))
		rec := httptest.NewRecorder()

		handler(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want %d", tc.name, rec.Code, http.StatusBadRequest)
		}
	}

}
