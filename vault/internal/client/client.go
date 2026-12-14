package client

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"vault/internal/auth"
	"vault/internal/store"
)

type Client struct {
	Endpoint string
	Token    string
	HTTP     *http.Client
}

func New(endpoint, token string) (*Client, error) {
	if endpoint == "" {
		endpoint = "http://127.0.0.1:9000"
	}
	endpoint = strings.TrimRight(endpoint, "/")
	if token == "" {
		dir, err := auth.DefaultDataDir()
		if err != nil {
			return nil, err
		}
		data, err := os.ReadFile(filepath.Join(dir, "token"))
		if err != nil {
			return nil, fmt.Errorf("read token (pass --token or run 'vault serve' first): %w", err)
		}
		token = strings.TrimSpace(string(data))
	}
	return &Client{
		Endpoint: endpoint,
		Token:    token,
		HTTP:     &http.Client{},
	}, nil
}

func (c *Client) do(method, path string, body io.Reader, contentType string) (*http.Response, error) {
	req, err := http.NewRequest(method, c.Endpoint+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	return c.HTTP.Do(req)
}

func decodeAPIError(resp *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &e) == nil && e.Error != "" {
		return fmt.Errorf("server returned %d: %s", resp.StatusCode, e.Error)
	}
	return fmt.Errorf("server returned %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
}

func (c *Client) CreateBucket(name string) (store.Bucket, error) {
	resp, err := c.do(http.MethodPut, "/"+url.PathEscape(name), nil, "")
	if err != nil {
		return store.Bucket{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		return store.Bucket{}, decodeAPIError(resp)
	}
	var b store.Bucket
	return b, json.NewDecoder(resp.Body).Decode(&b)
}

func (c *Client) ListBuckets() ([]store.Bucket, error) {
	resp, err := c.do(http.MethodGet, "/", nil, "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, decodeAPIError(resp)
	}
	var out struct {
		Buckets []store.Bucket `json:"buckets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out.Buckets, nil
}

func (c *Client) DeleteBucket(name string) error {
	resp, err := c.do(http.MethodDelete, "/"+url.PathEscape(name), nil, "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return decodeAPIError(resp)
	}
	return nil
}

func (c *Client) PutObject(bucket, key string, r io.Reader, contentType string) (store.ObjectMeta, error) {
	resp, err := c.do(http.MethodPut, "/"+url.PathEscape(bucket)+"/"+key, r, contentType)
	if err != nil {
		return store.ObjectMeta{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return store.ObjectMeta{}, decodeAPIError(resp)
	}
	var m store.ObjectMeta
	return m, json.NewDecoder(resp.Body).Decode(&m)
}

func (c *Client) GetObject(bucket, key string, dst io.Writer) error {
	resp, err := c.do(http.MethodGet, "/"+url.PathEscape(bucket)+"/"+key, nil, "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return decodeAPIError(resp)
	}
	_, err = io.Copy(dst, resp.Body)
	return err
}

func (c *Client) HeadObject(bucket, key string) (http.Header, error) {
	resp, err := c.do(http.MethodHead, "/"+url.PathEscape(bucket)+"/"+key, nil, "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, decodeAPIError(resp)
	}
	return resp.Header, nil
}

func (c *Client) DeleteObject(bucket, key string) error {
	resp, err := c.do(http.MethodDelete, "/"+url.PathEscape(bucket)+"/"+key, nil, "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		return decodeAPIError(resp)
	}
	return nil
}

func (c *Client) ListObjects(bucket, prefix, delimiter string) (store.ListResult, error) {
	q := url.Values{}
	q.Set("list-type", "2")
	if prefix != "" {
		q.Set("prefix", prefix)
	}
	if delimiter != "" {
		q.Set("delimiter", delimiter)
	}
	resp, err := c.do(http.MethodGet, "/"+url.PathEscape(bucket)+"?"+q.Encode(), nil, "")
	if err != nil {
		return store.ListResult{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return store.ListResult{}, decodeAPIError(resp)
	}
	var res store.ListResult
	return res, json.NewDecoder(resp.Body).Decode(&res)
}
