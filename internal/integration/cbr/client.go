package cbr

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/beevik/etree"
)

const cbrURL = "https://www.cbr.ru/DailyInfoWebServ/DailyInfo.asmx"

type Client struct {
	httpClient    *http.Client
	marginPercent float64
}

func NewClient(marginPercent float64) *Client {
	return &Client{
		httpClient:    &http.Client{Timeout: 10 * time.Second},
		marginPercent: marginPercent,
	}
}

func (c *Client) GetKeyRate() (float64, error) {
	soapRequest := buildSOAPRequest()
	rawBody, err := c.sendRequest(soapRequest)
	if err != nil {
		return 0, err
	}
	rate, err := parseXMLResponse(rawBody)
	if err != nil {
		return 0, err
	}
	return rate + c.marginPercent, nil
}

func buildSOAPRequest() string {
	fromDate := time.Now().AddDate(0, 0, -30).Format("2006-01-02")
	toDate := time.Now().Format("2006-01-02")
	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<soap12:Envelope xmlns:soap12="http://www.w3.org/2003/05/soap-envelope">
  <soap12:Body>
    <KeyRate xmlns="http://web.cbr.ru/">
      <fromDate>%s</fromDate>
      <ToDate>%s</ToDate>
    </KeyRate>
  </soap12:Body>
</soap12:Envelope>`, fromDate, toDate)
}

func (c *Client) sendRequest(soapRequest string) ([]byte, error) {
	req, err := http.NewRequest("POST", cbrURL, bytes.NewBuffer([]byte(soapRequest)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/soap+xml; charset=utf-8")
	req.Header.Set("SOAPAction", "http://web.cbr.ru/KeyRate")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request error: %w", err)
	}
	defer resp.Body.Close()

	rawBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	return rawBody, nil
}

func parseXMLResponse(rawBody []byte) (float64, error) {
	doc := etree.NewDocument()
	if err := doc.ReadFromBytes(rawBody); err != nil {
		return 0, fmt.Errorf("parse XML: %w", err)
	}

	krElements := doc.FindElements("//diffgram/KeyRate/KR")
	if len(krElements) == 0 {
		krElements = doc.FindElements("//KR")
	}
	if len(krElements) == 0 {
		return 0, errors.New("key rate data not found")
	}

	latestKR := krElements[len(krElements)-1]
	rateElement := latestKR.FindElement("./Rate")
	if rateElement == nil {
		return 0, errors.New("Rate tag missing")
	}

	rateStr := rateElement.Text()
	var rate float64
	if _, err := fmt.Sscanf(rateStr, "%f", &rate); err != nil {
		return 0, fmt.Errorf("convert rate: %w", err)
	}
	return rate, nil
}
