package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestOCRRouting(t *testing.T) {
	target, _ := url.Parse("https://praxis.invalid:16567/aps/fhir/api/r4")
	for _, tc := range []struct {
		path, method, destination string
		key                       bool
		status                    int
	}{
		{"/Patient", "GET", "https://praxis.invalid:16567/aps/fhir/api/r4/Patient", true, 200},
		{"/Observation", "POST", "https://praxis.invalid:16567/aps/fhir/api/r4/Observation", true, 200},
		{"/Encounter", "POST", "", false, 405},
		{"/Patient", "DELETE", "", false, 405},
		{"/Patient", "POST", "", false, 405},
		{"/_ocr_cdn/cdn/example", "GET", "https://praxis.invalid:16570/cdn/example", false, 200},
		{"/_ocr_cdn/cdn/example", "POST", "", false, 403},
	} {
		called := false
		transport := transportFunc(func(r *http.Request) (*http.Response, error) {
			called = true
			if r.URL.String() != tc.destination || r.Header.Get("Authorization") != "Bearer test" || r.Header.Get(capabilityHeader) != "" {
				t.Fatal("unexpected routing")
			}
			if !tc.key && (r.Header.Get("Cookie") != "" || r.Header.Get("X-FHIR-Profile") != "") {
				t.Fatal("unexpected FHIR or session headers on CDN request")
			}
			if tc.key && r.Header.Get("X-API-Key") != apiKey || !tc.key && r.Header.Get("X-API-Key") != "" {
				t.Fatal("unexpected key forwarding")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok")), Header: make(http.Header)}, nil
		})
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Host = "local"
		req.Header.Set(capabilityHeader, "test")
		req.Header.Set("X-API-Key", "caller")
		req.Header.Set("Cookie", "test-session=local")
		req.Header.Set("X-FHIR-Profile", "test-profile")
		req.Header.Set("Authorization", "Bearer test")
		out := httptest.NewRecorder()
		proxyHandler(ocrProxy, target, "test", "local", transport).ServeHTTP(out, req)
		if out.Code != tc.status || called != (tc.status == 200) {
			t.Fatal(tc.path, out.Code)
		}
	}
}

func TestClientTransfersContextInBodyAndOpensOneTimeCode(t *testing.T) {
	token := "synthetic-oauth"
	args := map[string]string{"kontextId": "ctx", "fhirBasisUrl": "https://example.invalid/aps/fhir/api/r4", "oAuthToken": token}
	code := strings.Repeat("c", 43)
	transport := transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != "POST" || r.URL.String() != "https://ocr.invalid/api/launch" || r.Header.Get("X-OCR-Request") != "1" {
			t.Fatal("unexpected launch request")
		}
		var got map[string]string
		if json.NewDecoder(r.Body).Decode(&got) != nil || !reflect.DeepEqual(args, got) {
			t.Fatal("incorrect handoff")
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"code":"` + code + `"}`))}, nil
	})
	link, err := ocrBrowserURL("https://ocr.invalid", args, transport)
	if err != nil || link != "https://ocr.invalid/#"+code {
		t.Fatal("unexpected browser address")
	}
}

func TestOCRRefusesRedirectsAndInvalidStartCodes(t *testing.T) {
	for _, tc := range []struct {
		status int
		reply  string
	}{
		{http.StatusTemporaryRedirect, ""},
		{http.StatusOK, `{"code":"invalid/code"}`},
	} {
		calls := 0
		transport := transportFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: tc.status, Header: http.Header{"Location": {"https://other.invalid/"}}, Body: io.NopCloser(strings.NewReader(tc.reply))}, nil
		})
		link, err := ocrBrowserURL("https://ocr.invalid", map[string]string{"kontextId": "ctx", "fhirBasisUrl": "https://example.invalid/aps/fhir/api/r4", "oAuthToken": "test"}, transport)
		if err == nil || link != "" || calls != 1 {
			t.Fatal("unexpected OCR launch result", tc.status, calls)
		}
	}
}

func TestOCRRequiresVerifiedTLS(t *testing.T) {
	config := `{"target":"https://praxis.invalid/aps/fhir/api/r4","allow_insecure_tls":true}`
	if err := serve(ocrProxy, strings.NewReader(config+"\n"), io.Discard); err == nil {
		t.Fatal("unverified OCR TLS accepted")
	}
}
