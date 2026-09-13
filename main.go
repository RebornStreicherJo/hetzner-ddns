package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	apiBaseURL = "https://api.hetzner.cloud/v1"
	ipv4URL    = "https://api.ipify.org"
)

type Config struct {
	APIToken string
	ZoneName string
	Records  []string
}

type Zone struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type zonesResponse struct {
	Zones []Zone `json:"zones"`
}

type RRSetRecord struct {
	Value   string `json:"value"`
	Comment string `json:"comment,omitempty"`
}

type RRSet struct {
	Name    string        `json:"name"`
	Type    string        `json:"type"`
	Records []RRSetRecord `json:"records"`
	TTL     int           `json:"ttl"`
}

type rrSetResponse struct {
	RRSet RRSet `json:"rrset"`
}

type setRecordsRequest struct {
	Records []RRSetRecord `json:"records"`
}

type actionResponse struct {
	Action struct {
		ID      int64  `json:"id"`
		Status  string `json:"status"`
		Command string `json:"command"`
		Error   *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	} `json:"action"`
}

func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)

	config, err := loadConfig()
	if err != nil {
		log.Fatalf("configuration error: %v", err)
	}

	client := &http.Client{
		Timeout: 15 * time.Second,
	}

	publicIP, err := getPublicIPv4(client)
	if err != nil {
		log.Fatalf("failed to determine public IPv4: %v", err)
	}

	log.Printf("public IPv4: %s", publicIP)

	zone, err := getZone(client, config.APIToken, config.ZoneName)
	if err != nil {
		log.Fatalf("failed to find zone %q: %v", config.ZoneName, err)
	}

	log.Printf("zone: %s (ID %d)", zone.Name, zone.ID)

	for _, record := range config.Records {
		if err := updateRecord(
			client,
			config,
			zone,
			record,
			publicIP,
		); err != nil {
			log.Fatalf(
				"failed to update record %q: %v",
				record,
				err,
			)
		}
	}
}

func loadConfig() (Config, error) {
	token := strings.TrimSpace(
		os.Getenv("HETZNER_API_TOKEN"),
	)

	zone := strings.TrimSpace(
		os.Getenv("HETZNER_ZONE"),
	)

	recordsEnv := strings.TrimSpace(
		os.Getenv("HETZNER_RECORDS"),
	)

	if token == "" {
		return Config{}, errors.New(
			"HETZNER_API_TOKEN is not set",
		)
	}

	if zone == "" {
		return Config{}, errors.New(
			"HETZNER_ZONE is not set",
		)
	}

	if recordsEnv == "" {
		return Config{}, errors.New(
			"HETZNER_RECORDS is not set",
		)
	}

	var records []string

	for _, record := range strings.Split(recordsEnv, ",") {
		record = strings.TrimSpace(record)

		if record == "" {
			continue
		}

		records = append(records, record)
	}

	if len(records) == 0 {
		return Config{}, errors.New(
			"HETZNER_RECORDS contains no valid records",
		)
	}

	return Config{
		APIToken: token,
		ZoneName: zone,
		Records:  records,
	}, nil
}

func getPublicIPv4(client *http.Client) (string, error) {
	req, err := http.NewRequest(
		http.MethodGet,
		ipv4URL,
		nil,
	)
	if err != nil {
		return "", err
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf(
			"ipify returned HTTP %d",
			resp.StatusCode,
		)
	}

	body, err := io.ReadAll(
		io.LimitReader(resp.Body, 1024),
	)
	if err != nil {
		return "", err
	}

	ip := strings.TrimSpace(string(body))

	parsedIP := net.ParseIP(ip)
	if parsedIP == nil {
		return "", fmt.Errorf(
			"ipify returned invalid IP address %q",
			ip,
		)
	}

	ipv4 := parsedIP.To4()
	if ipv4 == nil {
		return "", fmt.Errorf(
			"ipify returned non-IPv4 address %q",
			ip,
		)
	}

	return ipv4.String(), nil
}

func getZone(
	client *http.Client,
	token string,
	zoneName string,
) (*Zone, error) {
	var response zonesResponse

	if err := hetznerGET(
		client,
		token,
		"/zones",
		&response,
	); err != nil {
		return nil, err
	}

	for _, zone := range response.Zones {
		if strings.EqualFold(
			zone.Name,
			zoneName,
		) {
			return &zone, nil
		}
	}

	return nil, fmt.Errorf(
		"zone %q not found",
		zoneName,
	)
}

func updateRecord(
	client *http.Client,
	config Config,
	zone *Zone,
	record string,
	publicIP string,
) error {
	rrset, err := getRRSet(
		client,
		config.APIToken,
		zone.ID,
		record,
		"A",
	)
	if err != nil {
		return fmt.Errorf(
			"failed to get A record: %w",
			err,
		)
	}

	currentIP, err := getCurrentIPv4(rrset)
	if err != nil {
		return fmt.Errorf(
			"failed to determine current DNS value: %w",
			err,
		)
	}

	log.Printf(
		"DNS record %s.%s -> %s",
		formatRecordName(record),
		config.ZoneName,
		currentIP,
	)

	if currentIP == publicIP {
		log.Printf(
			"DNS record %s.%s is already up to date",
			formatRecordName(record),
			config.ZoneName,
		)

		return nil
	}

	log.Printf(
		"IP changed for %s.%s: %s -> %s",
		formatRecordName(record),
		config.ZoneName,
		currentIP,
		publicIP,
	)

	if err := updateRRSet(
		client,
		config.APIToken,
		zone.ID,
		record,
		"A",
		publicIP,
	); err != nil {
		return fmt.Errorf(
			"failed to update RRSet: %w",
			err,
		)
	}

	log.Printf(
		"successfully updated %s.%s -> %s",
		formatRecordName(record),
		config.ZoneName,
		publicIP,
	)

	return nil
}

func formatRecordName(record string) string {
	if record == "@" {
		return "@"
	}

	return record
}

func getRRSet(
	client *http.Client,
	token string,
	zoneID int64,
	recordName string,
	recordType string,
) (*RRSet, error) {
	path := fmt.Sprintf(
		"/zones/%d/rrsets/%s/%s",
		zoneID,
		recordName,
		recordType,
	)

	var response rrSetResponse

	if err := hetznerGET(
		client,
		token,
		path,
		&response,
	); err != nil {
		return nil, err
	}

	return &response.RRSet, nil
}

func getCurrentIPv4(rrset *RRSet) (string, error) {
	if len(rrset.Records) == 0 {
		return "", errors.New(
			"RRSet contains no records",
		)
	}

	ip := strings.TrimSpace(
		rrset.Records[0].Value,
	)

	parsedIP := net.ParseIP(ip)
	if parsedIP == nil {
		return "", fmt.Errorf(
			"RRSet contains invalid IP %q",
			ip,
		)
	}

	ipv4 := parsedIP.To4()
	if ipv4 == nil {
		return "", fmt.Errorf(
			"RRSet contains non-IPv4 address %q",
			ip,
		)
	}

	return ipv4.String(), nil
}

func updateRRSet(
	client *http.Client,
	token string,
	zoneID int64,
	recordName string,
	recordType string,
	ip string,
) error {
	path := fmt.Sprintf(
		"/zones/%d/rrsets/%s/%s/actions/set_records",
		zoneID,
		recordName,
		recordType,
	)

	requestBody := setRecordsRequest{
		Records: []RRSetRecord{
			{
				Value: ip,
			},
		},
	}

	var response actionResponse

	if err := hetznerPOST(
		client,
		token,
		path,
		requestBody,
		&response,
	); err != nil {
		return err
	}

	if response.Action.Error != nil {
		return fmt.Errorf(
			"Hetzner action failed: %s: %s",
			response.Action.Error.Code,
			response.Action.Error.Message,
		)
	}

	log.Printf(
		"Hetzner action %d started with status %s",
		response.Action.ID,
		response.Action.Status,
	)

	return nil
}

func hetznerGET(
	client *http.Client,
	token string,
	path string,
	target any,
) error {
	return hetznerRequest(
		client,
		token,
		http.MethodGet,
		path,
		nil,
		target,
	)
}

func hetznerPOST(
	client *http.Client,
	token string,
	path string,
	body any,
	target any,
) error {
	return hetznerRequest(
		client,
		token,
		http.MethodPost,
		path,
		body,
		target,
	)
}

func hetznerRequest(
	client *http.Client,
	token string,
	method string,
	path string,
	body any,
	target any,
) error {
	var bodyReader io.Reader

	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf(
				"marshal request body: %w",
				err,
			)
		}

		bodyReader = strings.NewReader(
			string(data),
		)
	}

	req, err := http.NewRequest(
		method,
		apiBaseURL+path,
		bodyReader,
	)
	if err != nil {
		return fmt.Errorf(
			"create request: %w",
			err,
		)
	}

	req.Header.Set(
		"Authorization",
		"Bearer "+token,
	)

	req.Header.Set(
		"Accept",
		"application/json",
	)

	if body != nil {
		req.Header.Set(
			"Content-Type",
			"application/json",
		)
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf(
			"HTTP request failed: %w",
			err,
		)
	}
	defer resp.Body.Close()

	responseBody, err := io.ReadAll(
		io.LimitReader(resp.Body, 1024*1024),
	)
	if err != nil {
		return fmt.Errorf(
			"read response: %w",
			err,
		)
	}

	if resp.StatusCode < 200 ||
		resp.StatusCode >= 300 {
		return fmt.Errorf(
			"Hetzner API returned HTTP %d: %s",
			resp.StatusCode,
			strings.TrimSpace(
				string(responseBody),
			),
		)
	}

	if target == nil ||
		len(responseBody) == 0 {
		return nil
	}

	if err := json.Unmarshal(
		responseBody,
		target,
	); err != nil {
		return fmt.Errorf(
			"decode Hetzner response: %w",
			err,
		)
	}

	return nil
}
