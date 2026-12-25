package farazsms

import (
	"encoding/json"
	"net/http"

	"go.uber.org/zap"
)

// apiMessage accepts both a JSON string and null from Faraz SMS responses.
type apiMessage string

func (m *apiMessage) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*m = ""
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	*m = apiMessage(s)
	return nil
}

type Service struct {
	Client     *http.Client
	Host       string
	LineNumber string
	Priority   int
	Logger     *zap.SugaredLogger
}

type customTransport struct {
	Base   http.RoundTripper
	Header http.Header
}

type SendSMSRequestBody struct {
	Text         string   `json:"text"`
	Recipients   []string `json:"recipients"`
	LineNumber   string   `json:"line_number"`
	NumberFormat string   `json:"number_format"`
}

type SendSmsResponse struct {
	Status  string     `json:"status"`
	Message apiMessage `json:"message"`
	Data    struct {
		ID     int64  `json:"id"`
		Type   string `json:"type"`
		Status string `json:"status"`
	} `json:"data"`
}

type GetStatusResponse struct {
	Status  string     `json:"status"`
	Message apiMessage `json:"message"`
	Data    struct {
		CurrentPage int `json:"current_page"`
		PerPage     int `json:"per_page"`
		Total       int `json:"total"`
		LastPage    int `json:"last_page"`
		Data        []struct {
			ID          int64  `json:"id"`
			RequestID   int64  `json:"request_id"`
			Destination string `json:"destination"`
			Status      string `json:"status"`
		} `json:"data"`
	} `json:"data"`
}

type VerifyResponseBody struct {
	Status  string     `json:"status"`
	Message apiMessage `json:"message"`
	Data    struct {
		BalanceAmount int `json:"balanceAmount"`
		BalanceCount  int `json:"balanceCount"`
	} `json:"data"`
}
