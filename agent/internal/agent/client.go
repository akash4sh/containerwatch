package agent

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"time"

	"github.com/akash4sh/containerwatch/agent/internal/collect"
)

type Client struct {
	origin string
	http   *http.Client
}

type Identity struct {
	HostID     string    `json:"host_id"`
	AgentID    string    `json:"agent_id"`
	Credential string    `json:"credential"`
	ExpiresAt  time.Time `json:"expires_at"`
}

type HTTPError int

func (e HTTPError) Error() string { return fmt.Sprintf("agent API returned HTTP %d", e) }

var ErrConnection = errors.New("agent API connection failed")

func NewClient(origin, caPath string) (*Client, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("CW_AGENT_BACKEND_URL must be an HTTPS origin")
	}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	if caPath != "" {
		certs, err := x509.SystemCertPool()
		if err != nil {
			certs = x509.NewCertPool()
		}
		pem, err := os.ReadFile(caPath)
		if err != nil || !certs.AppendCertsFromPEM(pem) {
			return nil, errors.New("cannot load CW_AGENT_CA_FILE")
		}
		tlsConfig.RootCAs = certs
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = tlsConfig
	return &Client{
		origin: "https://" + u.Host,
		http: &http.Client{
			Transport: transport, Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

type metadata struct {
	SchemaVersion int    `json:"schema_version"`
	Health        string `json:"health"`
	Hostname      string `json:"hostname"`
	OS            string `json:"os"`
	Architecture  string `json:"architecture"`
	Version       string `json:"agent_version"`
}

func heartbeatMetadata(version string) (metadata, error) {
	hostname, err := os.Hostname()
	if err != nil {
		return metadata{}, errors.New("cannot read the local hostname")
	}
	return metadata{1, "ok", hostname, runtime.GOOS, runtime.GOARCH, version}, nil
}

func (c *Client) send(ctx context.Context, path, secret string, payload any, status int, result any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.origin+"/api/v1/agent/"+path, bytes.NewReader(body))
	if err != nil {
		return errors.New("cannot build agent API request")
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("Content-Type", "application/json")
	response, err := c.http.Do(req)
	if err != nil {
		return ErrConnection
	}
	defer response.Body.Close()
	if response.StatusCode != status {
		return HTTPError(response.StatusCode)
	}
	if result == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 8192)).Decode(result); err != nil {
		return errors.New("invalid enrollment response")
	}
	return nil
}

func (c *Client) Enroll(ctx context.Context, token, version string) (Identity, error) {
	var response struct{ Data Identity }
	payload, err := heartbeatMetadata(version)
	if err != nil {
		return Identity{}, err
	}
	if err := c.send(ctx, "enroll", token, payload, 201, &response); err != nil {
		return Identity{}, err
	}
	if !response.Data.valid() {
		return Identity{}, errors.New("invalid enrollment identity")
	}
	return response.Data, nil
}

func (c *Client) Heartbeat(ctx context.Context, identity Identity, version string) error {
	payload, err := heartbeatMetadata(version)
	if err != nil {
		return err
	}
	return c.send(ctx, "heartbeat", identity.Credential, payload, 204, nil)
}

func (c *Client) Telemetry(ctx context.Context, identity Identity, snapshot collect.Snapshot) error {
	return c.send(ctx, "telemetry", identity.Credential, snapshot, 204, nil)
}

func (i Identity) valid() bool {
	return len(i.HostID) == 36 && len(i.AgentID) == 36 && len(i.Credential) == 47 &&
		!i.ExpiresAt.IsZero()
}
