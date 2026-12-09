package cache

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// UpstashClient executes Redis commands using the Upstash REST API.
type UpstashClient struct {
	RestUrl   string
	RestToken string
}

var redisHTTPClient = &http.Client{Timeout: 5 * time.Second}

func NewUpstashClient(restURL, restToken string) *UpstashClient {
	return &UpstashClient{RestUrl: strings.TrimRight(restURL, "/"), RestToken: restToken}
}

func (u *UpstashClient) command(result any, args ...string) error {
	if u == nil || u.RestUrl == "" || u.RestToken == "" {
		return fmt.Errorf("upstash is not configured")
	}
	body, err := json.Marshal(args)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, u.RestUrl, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+u.RestToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := redisHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("upstash %s returned HTTP %d", args[0], resp.StatusCode)
	}
	var envelope struct {
		Result json.RawMessage `json:"result"`
		Error  string          `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		return err
	}
	if envelope.Error != "" {
		return fmt.Errorf("upstash %s: %s", args[0], envelope.Error)
	}
	return json.Unmarshal(envelope.Result, result)
}

func (u *UpstashClient) Store(key string, value []byte) error {
	return u.StoreWithTTL(key, value, 0)
}

func (u *UpstashClient) StoreWithTTL(key string, value []byte, seconds int) error {
	args := []string{"SET", key, string(value)}
	if seconds > 0 {
		args = append(args, "EX", strconv.Itoa(seconds))
	}
	var result string
	return u.command(&result, args...)
}

// Retrieve returns nil for a missing key and a non-nil slice for an empty value.
func (u *UpstashClient) Retrieve(key string) ([]byte, error) {
	var result *string
	if err := u.command(&result, "GET", key); err != nil || result == nil {
		return nil, err
	}
	return []byte(*result), nil
}

// Eval runs one atomic operation over the specified Redis keys.
func (u *UpstashClient) Eval(script string, keys, args []string, result any) error {
	command := append([]string{"EVAL", script, strconv.Itoa(len(keys))}, keys...)
	return u.command(result, append(command, args...)...)
}
