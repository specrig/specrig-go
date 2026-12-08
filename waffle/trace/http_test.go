package trace

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestACompressedRefusalIsNamedByItsType(t *testing.T) {
	Enable("shop")
	server := httptest.NewServer(HTTP(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(http.StatusUnprocessableEntity)
		gz := gzip.NewWriter(w)
		_, _ = gz.Write([]byte(`{"code":422,"type":"wrong_captcha"}`))
		_ = gz.Close()
	})))
	t.Cleanup(server.Close)

	response, err := http.Get(server.URL + "/register")
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()

	got := recorded(t, "in", "GET /register")
	if got.Error != "HTTP 422 wrong_captcha" {
		t.Errorf("the refusal is recorded as %q", got.Error)
	}
	if string(got.Response) != `{"code":422,"type":"wrong_captcha"}` {
		t.Errorf("the answer is recorded as %s", got.Response)
	}
}

func TestAnAnswerIsNamedByItsStatus(t *testing.T) {
	Enable("shop")
	server := httptest.NewServer(HTTP(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})))
	t.Cleanup(server.Close)

	request, err := http.NewRequest(http.MethodDelete, server.URL+"/orders", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()

	got := recorded(t, "in", "DELETE /orders")
	if got.Answered != "HTTP 204" || got.Error != "" {
		t.Errorf("the answer is recorded as %q, the refusal as %q", got.Answered, got.Error)
	}
}

func TestAHandlerTakesItsConnectionOverUnderTheRecord(t *testing.T) {
	Enable("shop")
	server := httptest.NewServer(HTTP(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, buffered, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Errorf("the connection under the record cannot be taken over: %v", err)
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = buffered.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 5\r\nConnection: close\r\n\r\ntaken")
		_ = buffered.Flush()
	})))
	t.Cleanup(server.Close)

	response, err := http.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}

	if string(body) != "taken" {
		t.Errorf("the answer is %q, not the one the handler wrote on the connection", body)
	}
}
