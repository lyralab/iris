package farazsms

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/root-ali/iris/pkg/notifications"
	"go.uber.org/zap"
)

func testLogger() *zap.SugaredLogger {
	return zap.NewNop().Sugar()
}

func newTestService(host string) *Service {
	svc := NewFarazsmsService("test-api-key", "3000505", 6, testLogger())
	svc.Host = host
	return svc
}

func TestGetNameFlagPriority(t *testing.T) {
	svc := NewFarazsmsService("test-api-key", "3000505", 6, testLogger())
	if svc.GetName() != "Farazsms" {
		t.Errorf("GetName() = %q, want Farazsms", svc.GetName())
	}
	if svc.GetFlag() != "sms" {
		t.Errorf("GetFlag() = %q, want sms", svc.GetFlag())
	}
	if svc.GetPriority() != 6 {
		t.Errorf("GetPriority() = %d, want 6", svc.GetPriority())
	}
	if svc.Host != Host {
		t.Errorf("Host = %q, want %q", svc.Host, Host)
	}
}

func TestSendSuccessVerifiesURLHeaderAndPayload(t *testing.T) {
	var gotMethod, gotPath, gotAPIKey, gotContentType, gotAccept string
	var gotBody SendSMSRequestBody

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotAPIKey = r.Header.Get("Api-Key")
		gotContentType = r.Header.Get("Content-Type")
		gotAccept = r.Header.Get("Accept")
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		if err := json.Unmarshal(body, &gotBody); err != nil {
			t.Errorf("unmarshal body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"success","message":"","data":{"id":6976329,"type":"simple","status":"in-queue"}}`))
	}))
	defer server.Close()

	svc := newTestService(server.URL)
	ids, err := svc.Send(notifications.Message{
		State:     "firing",
		Subject:   "Disk full",
		Message:   "root volume is 95%",
		Time:      "2026-12-25 09:00:00",
		Receptors: []string{"09120000000", "09120000001"},
	})
	if err != nil {
		t.Fatalf("Send returned error: %v", err)
	}
	if gotMethod != http.MethodPost {
		t.Errorf("method = %q, want POST", gotMethod)
	}
	if gotPath != "/ws/v1/sms/simple" {
		t.Errorf("path = %q, want /ws/v1/sms/simple", gotPath)
	}
	if gotAPIKey != "test-api-key" {
		t.Errorf("Api-Key = %q, want test-api-key", gotAPIKey)
	}
	if gotContentType != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", gotContentType)
	}
	if gotAccept != "application/json" {
		t.Errorf("Accept = %q, want application/json", gotAccept)
	}
	if gotBody.LineNumber != "3000505" {
		t.Errorf("line_number = %q, want 3000505", gotBody.LineNumber)
	}
	if gotBody.NumberFormat != "english" {
		t.Errorf("number_format = %q, want english", gotBody.NumberFormat)
	}
	if len(gotBody.Recipients) != 2 || gotBody.Recipients[0] != "09120000000" || gotBody.Recipients[1] != "09120000001" {
		t.Errorf("recipients = %#v, want [09120000000 09120000001]", gotBody.Recipients)
	}
	if gotBody.Text == "" {
		t.Error("text is empty")
	}
	if len(ids) != 2 || ids[0] != "6976329" || ids[1] != "6976329" {
		t.Errorf("ids = %#v, want [6976329 6976329]", ids)
	}
}

func TestSendResolvedFormatsMessage(t *testing.T) {
	var gotBody SendSMSRequestBody
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"success","message":"","data":{"id":1,"type":"simple","status":"in-queue"}}`))
	}))
	defer server.Close()

	svc := newTestService(server.URL)
	_, err := svc.Send(notifications.Message{
		State:     "resolved",
		Subject:   "Disk full",
		Message:   "root volume recovered",
		Time:      "2026-12-25 09:05:00",
		Receptors: []string{"09120000000"},
	})
	if err != nil {
		t.Fatalf("Send returned error: %v", err)
	}
	if !strings.HasPrefix(gotBody.Text, "✅ Resolved") {
		t.Errorf("resolved text = %q, want prefix ✅ Resolved", gotBody.Text)
	}
}

func TestSendHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"status":"error","data":null,"message":"Unauthorized"}`))
	}))
	defer server.Close()

	svc := newTestService(server.URL)
	ids, err := svc.Send(notifications.Message{
		State:     "firing",
		Subject:   "Disk full",
		Message:   "root volume is 95%",
		Time:      "2026-12-25 09:00:00",
		Receptors: []string{"09120000000"},
	})
	if err == nil {
		t.Fatal("expected error for HTTP 401")
	}
	if ids != nil {
		t.Errorf("ids = %#v, want nil", ids)
	}
}

func TestSendAPIErrorStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"error","message":"insufficient balance","data":{}}`))
	}))
	defer server.Close()

	svc := newTestService(server.URL)
	_, err := svc.Send(notifications.Message{
		State:     "firing",
		Subject:   "Disk full",
		Message:   "root volume is 95%",
		Time:      "2026-12-25 09:00:00",
		Receptors: []string{"09120000000"},
	})
	if err == nil {
		t.Fatal("expected error for API error status")
	}
}

func TestSendInvalidJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`not-json`))
	}))
	defer server.Close()

	svc := newTestService(server.URL)
	_, err := svc.Send(notifications.Message{
		State:     "firing",
		Receptors: []string{"09120000000"},
	})
	if err == nil {
		t.Fatal("expected error for invalid JSON response")
	}
}

func TestSendTransportError(t *testing.T) {
	svc := newTestService("http://127.0.0.1:1")
	_, err := svc.Send(notifications.Message{
		State:     "firing",
		Receptors: []string{"09120000000"},
	})
	if err == nil {
		t.Fatal("expected transport error")
	}
}

func TestVerifySuccess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %q, want GET", r.Method)
		}
		if r.URL.Path != "/ws/v1/account/balance" {
			t.Errorf("path = %q, want /ws/v1/account/balance", r.URL.Path)
		}
		if r.Header.Get("Api-Key") != "test-api-key" {
			t.Errorf("Api-Key = %q, want test-api-key", r.Header.Get("Api-Key"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"success","message":null,"data":{"balanceAmount":5000,"balanceCount":25}}`))
	}))
	defer server.Close()

	svc := newTestService(server.URL)
	got, err := svc.Verify()
	if err != nil {
		t.Fatalf("Verify returned error: %v", err)
	}
	if got != "5000" {
		t.Errorf("Verify() = %q, want 5000", got)
	}
}

func TestVerifyHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"status":"error","data":null,"message":"Unauthorized"}`))
	}))
	defer server.Close()

	svc := newTestService(server.URL)
	got, err := svc.Verify()
	if err == nil {
		t.Fatal("expected error for HTTP 401")
	}
	if got != "" {
		t.Errorf("Verify() = %q, want empty", got)
	}
}

func TestStatusDelivered(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ws/v1/send_request/6976329/items" {
			t.Errorf("path = %q, want /ws/v1/send_request/6976329/items", r.URL.Path)
		}
		if r.Header.Get("Api-Key") != "test-api-key" {
			t.Errorf("Api-Key = %q, want test-api-key", r.Header.Get("Api-Key"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"success","message":"","data":{"current_page":1,"per_page":20,"total":1,"last_page":1,"data":[{"id":11,"request_id":6976329,"destination":"09120000000","status":"delivered"}]}}`))
	}))
	defer server.Close()

	svc := newTestService(server.URL)
	status, err := svc.Status("6976329")
	if err != nil {
		t.Fatalf("Status returned error: %v", err)
	}
	if status != notifications.TypeMessageStatusDelivered {
		t.Errorf("status = %v, want delivered", status)
	}
}

func TestStatusFailed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"success","message":"","data":{"data":[{"id":11,"request_id":6976329,"destination":"09120000000","status":"delivery-failure"}]}}`))
	}))
	defer server.Close()

	svc := newTestService(server.URL)
	status, err := svc.Status("6976329")
	if err == nil {
		t.Fatal("expected error for failed delivery")
	}
	if status != notifications.TypeMessageStatusFailed {
		t.Errorf("status = %v, want failed", status)
	}
}

func TestStatusHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	svc := newTestService(server.URL)
	_, err := svc.Status("6976329")
	if err == nil {
		t.Fatal("expected error for HTTP 500")
	}
}
