package farazsms

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/root-ali/iris/internal/apperr"
	"github.com/root-ali/iris/pkg/notifications"
	"go.uber.org/zap"
)

var (
	Host = "https://api.farazsms.com"
)

func NewFarazsmsService(apikey string, lineNumber string, p int, logger *zap.SugaredLogger) *Service {
	client := createAPIHandler(apikey)
	return &Service{Client: client, Host: Host, Priority: p, LineNumber: lineNumber, Logger: logger}
}

func (s *Service) Send(message notifications.Message) ([]string, error) {
	text := ""
	if message.State == "firing" {
		text = "🚨 Firing \n" + message.Subject + "\n" + message.Message + "\nTime: " + message.Time
	} else if message.State == "resolved" {
		text = "✅ Resolved \n" + message.Subject + "\n" + message.Message + "\nTime: " + message.Time
	}
	requestBody := SendSMSRequestBody{
		Text:         text,
		Recipients:   message.Receptors,
		LineNumber:   s.LineNumber,
		NumberFormat: "english",
	}

	rbj, err := json.Marshal(requestBody)
	if err != nil {
		s.Logger.Errorw("Cannot marshal request body", "error", err)
		return nil, err
	}
	req, err := http.NewRequest("POST", s.Host+"/ws/v1/sms/simple", io.NopCloser(bytes.NewReader(rbj)))
	if err != nil {
		s.Logger.Errorw("Cannot build request", "error", err)
		return nil, err
	}
	resp, err := s.Client.Do(req)
	if err != nil {
		s.Logger.Errorw("Cannot send request", "error", err)
		return nil, err
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		respBody, _ := io.ReadAll(resp.Body)
		defer func(Body io.ReadCloser) {
			err := Body.Close()
			if err != nil {

			}
		}(resp.Body)
		s.Logger.Errorw("Farazsms returned non-200 status code",
			"body", string(respBody),
			"status", resp.StatusCode,
			"error", fmt.Errorf("http status code %d", resp.StatusCode),
		)
		return nil, fmt.Errorf("http status code %d", resp.StatusCode)
	}

	defer func(Body io.ReadCloser) {
		err := Body.Close()
		if err != nil {

		}
	}(resp.Body)

	bodyData, err := io.ReadAll(resp.Body)
	if err != nil {
		s.Logger.Errorw("Cannot read response body", "error", err)
		return nil, err
	}
	var rsp SendSmsResponse
	err = json.Unmarshal(bodyData, &rsp)
	s.Logger.Infow("Farazsms returned response", " body", string(bodyData))
	s.Logger.Infow("Farazsms response status", "status",
		rsp.Status, "message", rsp.Message, "data", rsp.Data)
	if err != nil {
		s.Logger.Errorw("Cannot unmarshal response body", "error", rsp)
		return nil, err
	}
	if rsp.Status != "success" {
		s.Logger.Errorw("Farazsms returned error status",
			"status", rsp.Status,
			"message", rsp.Message,
		)
		return nil, fmt.Errorf("farazsms returned error status: %s, message: %s", rsp.Status, rsp.Message)
	}

	messageID := strconv.FormatInt(rsp.Data.ID, 10)
	messageIDs := make([]string, 0, len(message.Receptors))
	if len(message.Receptors) == 0 {
		messageIDs = append(messageIDs, messageID)
	} else {
		for range message.Receptors {
			messageIDs = append(messageIDs, messageID)
		}
	}

	s.Logger.Infow("Farazsms service sent message successfully", "status", resp.StatusCode)
	return messageIDs, nil
}

func (s *Service) Status(messageId string) (notifications.MessageStatusType, error) {
	messageStatus := notifications.MessageStatusType(1)
	req, err := http.NewRequest("GET", s.Host+"/ws/v1/send_request/"+messageId+"/items", nil)
	if err != nil {
		s.Logger.Errorw("Cannot build request", "error", err)
		messageStatus = notifications.MessageStatusType(-1)
		return messageStatus, err
	}

	resp, err := s.Client.Do(req)
	if err != nil {
		s.Logger.Errorw("Cannot send request", "error", err)
		messageStatus = notifications.MessageStatusType(-1)
		return messageStatus, err
	}
	s.Logger.Infow("Farazsms status response", "status_code", resp.StatusCode, "messageId", messageId)
	if resp.StatusCode != http.StatusOK {
		messageStatus = notifications.MessageStatusType(-1)
		return messageStatus, fmt.Errorf("http status code %d", resp.StatusCode)
	}
	defer func(Body io.ReadCloser) {
		err := Body.Close()
		if err != nil {
			s.Logger.Errorw("Cannot read response body", "error", err)
			return
		}
	}(resp.Body)
	bodyData, err := io.ReadAll(resp.Body)
	if err != nil {
		s.Logger.Errorw("Cannot read response body", "error", err)
		messageStatus = notifications.MessageStatusType(-1)
		return messageStatus, err
	}

	var rsp GetStatusResponse
	err = json.Unmarshal(bodyData, &rsp)
	if err != nil {
		s.Logger.Errorw("Cannot unmarshal response body", "error", err)
		messageStatus = notifications.MessageStatusType(-1)
		return messageStatus, err
	}
	if rsp.Status != "success" {
		messageStatus = notifications.MessageStatusType(-1)
		return messageStatus, fmt.Errorf("farazsms returned error status: %s, message: %s", rsp.Status, rsp.Message)
	}

	delivered, failed, pending := 0, 0, 0
	for _, item := range rsp.Data.Data {
		switch item.Status {
		case "delivered":
			delivered++
		case "send-failure", "delivery-failure", "system-error", "blacklist":
			failed++
		default:
			pending++
		}
	}
	s.Logger.Infow("Farazsms status response", "delivered", delivered, "failed", failed, "pending", pending, "messageId", messageId)
	if pending > 0 || (delivered == 0 && failed == 0) {
		messageStatus = notifications.TypeMessageStatusSent
		return messageStatus, nil
	}
	if failed > 0 && delivered == 0 {
		messageStatus = notifications.TypeMessageStatusFailed
		return messageStatus, apperr.New("failed to deliver message")
	}
	messageStatus = notifications.TypeMessageStatusDelivered
	s.Logger.Infow("Farazsms status message", "status", messageStatus, "messageId", messageId)
	return messageStatus, nil
}

func createAPIHandler(apikey string) *http.Client {
	headers := http.Header{
		"Accept":       {"application/json"},
		"Content-Type": {"application/json"},
		"Api-Key":      {apikey},
	}
	client := &http.Client{
		Timeout: time.Second * 10,
		Transport: &customTransport{
			Base:   http.DefaultTransport,
			Header: headers,
		},
	}
	return client
}

func (s *Service) GetName() string {
	return "Farazsms"
}

func (s *Service) GetFlag() string {
	return "sms"
}

func (s *Service) GetPriority() int {
	return s.Priority
}

func (s *Service) Verify() (string, error) {
	req, err := http.NewRequest("GET", s.Host+"/ws/v1/account/balance", nil)
	if err != nil {
		s.Logger.Errorw("Cannot build request", "error", err)
		return "", err
	}
	resp, err := s.Client.Do(req)
	if err != nil {
		s.Logger.Errorw("Cannot send request", "error", err)
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		defer func(Body io.ReadCloser) {
			err := Body.Close()
			if err != nil {

			}
		}(resp.Body)
		s.Logger.Errorw("Farazsms returned non-200 status code",
			"body", string(respBody),
			"status", resp.StatusCode,
			"error", fmt.Errorf("http status code %d", resp.StatusCode),
		)
		return "", fmt.Errorf("http status code %d", resp.StatusCode)
	}
	respBody, _ := io.ReadAll(resp.Body)
	defer func(Body io.ReadCloser) {
		err := Body.Close()
		if err != nil {

		}
	}(resp.Body)
	var verifyResponse VerifyResponseBody
	if err := json.Unmarshal(respBody, &verifyResponse); err != nil {
		s.Logger.Errorw("Cannot unmarshal response body", "error", err)
		return "", err
	}
	if verifyResponse.Status != "success" {
		s.Logger.Errorw("Farazsms returned error status",
			"status", verifyResponse.Status,
			"message", verifyResponse.Message,
		)
		return "", fmt.Errorf("farazsms returned error status: %s, message: %s", verifyResponse.Status, verifyResponse.Message)
	}
	s.Logger.Infow("Farazsms verify response", "status", verifyResponse.Status, "message", verifyResponse.Message)
	return strconv.Itoa(verifyResponse.Data.BalanceAmount), nil
}

func (t *customTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	for k, v := range t.Header {
		for _, vv := range v {
			req.Header.Add(k, vv)
		}
	}
	return t.Base.RoundTrip(req)
}
