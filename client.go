package shenyu

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type tokenEntry struct {
	value     string
	expiresAt time.Time
}

// Client registers services and metadata to Apache ShenYu admin over HTTP.
type Client struct {
	servers          []string
	username         string
	password         string
	tokenTTL         time.Duration
	httpClient       *http.Client
	metadataDefaults MetaDataRegisterDTO

	mu       sync.Mutex
	tokens   map[string]tokenEntry
	lastURI  *URIRegisterDTO
	lastDocs any
}

// NewClient creates a ShenYu HTTP register client.
func NewClient(config Config, options ...Option) (*Client, error) {
	servers := normalizeServers(splitServers(config.ServerList, config.ServerLists))
	if len(servers) == 0 {
		return nil, errors.New("shenyu: server lists is empty")
	}
	if config.Username == "" {
		return nil, errors.New("shenyu: username is empty")
	}
	if config.Password == "" {
		return nil, errors.New("shenyu: password is empty")
	}

	password := config.Password
	if config.AESSecretKey != "" || config.AESSecretIV != "" {
		encrypted, err := encryptPassword(config.AESSecretKey, config.AESSecretIV, password)
		if err != nil {
			return nil, err
		}
		password = encrypted
	}

	tokenTTL := config.TokenTTL
	if tokenTTL <= 0 {
		tokenTTL = 24 * time.Hour
	}

	client := &Client{
		servers:          servers,
		username:         config.Username,
		password:         password,
		tokenTTL:         tokenTTL,
		httpClient:       http.DefaultClient,
		metadataDefaults: withBuiltInMetadataDefaults(config.MetadataDefaults),
		tokens:           make(map[string]tokenEntry),
	}
	for _, option := range options {
		option(client)
	}
	return client, nil
}

// Option customizes Client behavior.
type Option func(*Client)

// WithHTTPClient sets the HTTP client used for ShenYu admin requests.
func WithHTTPClient(httpClient *http.Client) Option {
	return func(client *Client) {
		if httpClient != nil {
			client.httpClient = httpClient
		}
	}
}

// PersistURI registers a service instance URI.
func (c *Client) PersistURI(ctx context.Context, dto URIRegisterDTO) error {
	c.lastURI = cloneURI(dto)
	return c.register(ctx, dto, uriPath, typeURI)
}

// Offline unregisters a service instance from ShenYu admin.
func (c *Client) Offline(ctx context.Context, dto URIRegisterDTO) error {
	return c.unregister(ctx, dto)
}

// SendHeartbeat sends a heartbeat for a service instance.
func (c *Client) SendHeartbeat(ctx context.Context, dto URIRegisterDTO) error {
	dto.EventType = eventHeartbeat
	return c.heartbeat(ctx, dto, uriPath)
}

// PersistInterface registers metadata for one interface/path.
func (c *Client) PersistInterface(ctx context.Context, dto MetaDataRegisterDTO) error {
	dto = c.applyMetadataDefaults(dto)
	return c.register(ctx, dto, metaPath, typeMeta)
}

// PersistAPIDoc registers API documentation payloads.
func (c *Client) PersistAPIDoc(ctx context.Context, payload any) error {
	c.lastDocs = payload
	return c.register(ctx, payload, apiDocPath, typeAPIDoc)
}

// PersistDiscoveryConfig registers discovery configuration payloads.
func (c *Client) PersistDiscoveryConfig(ctx context.Context, payload any) error {
	return c.register(ctx, payload, discoveryConfigPath, typeDiscoveryConfig)
}

// Close marks the last registered URI and API doc offline, mirroring the Java client.
func (c *Client) Close(ctx context.Context) error {
	var errs []error
	if c.lastURI != nil {
		dto := *c.lastURI
		dto.EventType = eventDeleted
		if err := c.register(ctx, dto, uriPath, typeURI); err != nil {
			errs = append(errs, err)
		}
	}
	if c.lastDocs != nil {
		payload := withEventType(c.lastDocs, eventOffline)
		if err := c.register(ctx, payload, apiDocPath, typeAPIDoc); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (c *Client) register(ctx context.Context, payload any, path string, registerType string) error {
	return c.doOnServers(ctx, func(ctx context.Context, server string) error {
		token, err := c.accessToken(ctx, server)
		if err != nil {
			return err
		}
		return c.postJSON(ctx, server+path, payload, registerType, token)
	})
}

func (c *Client) heartbeat(ctx context.Context, payload any, path string) error {
	return c.doOnServers(ctx, func(ctx context.Context, server string) error {
		token, err := c.accessToken(ctx, server)
		if err != nil {
			return err
		}
		return c.postJSON(ctx, server+path, payload, typeHeartbeat, token)
	})
}

func (c *Client) unregister(ctx context.Context, payload any) error {
	return c.doOnServers(ctx, func(ctx context.Context, server string) error {
		token, err := c.accessToken(ctx, server)
		if err != nil {
			return err
		}
		return c.postJSON(ctx, server+offlinePath, payload, "offline", token)
	})
}

func (c *Client) doOnServers(ctx context.Context, fn func(context.Context, string) error) error {
	var errs []error
	successes := 0
	for _, server := range c.servers {
		if err := fn(ctx, server); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", server, err))
			continue
		}
		successes++
	}
	if successes > 0 {
		return nil
	}
	return errors.Join(errs...)
}

func (c *Client) accessToken(ctx context.Context, server string) (string, error) {
	now := time.Now()
	c.mu.Lock()
	entry, ok := c.tokens[server]
	if ok && entry.value != "" && now.Before(entry.expiresAt) {
		c.mu.Unlock()
		return entry.value, nil
	}
	c.mu.Unlock()

	token, ttl, err := c.login(ctx, server)
	if err != nil {
		return "", err
	}
	if token == "" {
		return "", errors.New("shenyu: login returned empty token")
	}
	if ttl <= 0 {
		ttl = c.tokenTTL
	}

	c.mu.Lock()
	c.tokens[server] = tokenEntry{value: token, expiresAt: now.Add(ttl)}
	c.mu.Unlock()
	return token, nil
}

func (c *Client) login(ctx context.Context, server string) (string, time.Duration, error) {
	endpoint, err := url.Parse(server + loginPath)
	if err != nil {
		return "", 0, err
	}
	query := endpoint.Query()
	query.Set("userName", c.username)
	query.Set("password", c.password)
	endpoint.RawQuery = query.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return "", 0, err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", 0, err
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return "", 0, fmt.Errorf("shenyu: login status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var login LoginResponse
	if err := json.Unmarshal(body, &login); err != nil {
		return "", 0, err
	}
	if login.Code != http.StatusOK {
		return "", 0, fmt.Errorf("shenyu: login failed code=%d message=%q", login.Code, login.Message)
	}
	return login.Data.Token, time.Duration(login.Data.ExpiredTime) * time.Millisecond, nil
}

func (c *Client) postJSON(ctx context.Context, endpoint string, payload any, registerType string, accessToken string) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(headerAccessToken, accessToken)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("shenyu: %s status %d: %s", registerType, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	if strings.TrimSpace(string(respBody)) != responseSuccess {
		return fmt.Errorf("shenyu: %s register failed: %s", registerType, strings.TrimSpace(string(respBody)))
	}
	return nil
}

func splitServers(serverList string, serverLists []string) []string {
	servers := make([]string, 0, len(serverLists)+1)
	if serverList != "" {
		servers = append(servers, strings.Split(serverList, ",")...)
	}
	servers = append(servers, serverLists...)
	return servers
}

func withBuiltInMetadataDefaults(defaults MetaDataRegisterDTO) MetaDataRegisterDTO {
	if defaults.RPCType == "" {
		defaults.RPCType = RPCTypeHTTP
	}
	if !defaults.Enabled {
		defaults.Enabled = true
	}
	if defaults.RPCExt == "" {
		defaults.RPCExt = `{"loadbalance":"hash","retries":3,"timeout":-1}`
	}
	return defaults
}

func (c *Client) applyMetadataDefaults(dto MetaDataRegisterDTO) MetaDataRegisterDTO {
	defaults := c.metadataDefaults
	if dto.AppName == "" {
		dto.AppName = defaults.AppName
	}
	if dto.ContextPath == "" {
		dto.ContextPath = defaults.ContextPath
	}
	if dto.PathDesc == "" {
		dto.PathDesc = defaults.PathDesc
	}
	if dto.RPCType == "" {
		dto.RPCType = defaults.RPCType
	}
	if dto.ServiceName == "" {
		dto.ServiceName = defaults.ServiceName
		if dto.ServiceName == "" {
			dto.ServiceName = dto.AppName
		}
	}
	if dto.MethodName == "" {
		dto.MethodName = defaults.MethodName
	}
	if dto.RuleName == "" {
		dto.RuleName = defaults.RuleName
		if dto.RuleName == "" && dto.ContextPath != "" && dto.Path != "" {
			dto.RuleName = strings.TrimRight(dto.ContextPath, "/") + "/" + strings.TrimLeft(dto.Path, "/")
		}
	}
	if dto.ParameterTypes == "" {
		dto.ParameterTypes = defaults.ParameterTypes
	}
	if dto.RPCExt == "" {
		dto.RPCExt = defaults.RPCExt
	}
	if !dto.Enabled {
		dto.Enabled = defaults.Enabled
	}
	if dto.Host == "" {
		dto.Host = defaults.Host
	}
	if dto.Port == 0 {
		dto.Port = defaults.Port
	}
	if dto.PluginNames == nil {
		dto.PluginNames = defaults.PluginNames
	}
	if !dto.RegisterMetaData {
		dto.RegisterMetaData = defaults.RegisterMetaData
	}
	return dto
}

func normalizeServers(servers []string) []string {
	normalized := make([]string, 0, len(servers))
	for _, server := range servers {
		server = strings.TrimRight(strings.TrimSpace(server), "/")
		if server == "" {
			continue
		}
		normalized = append(normalized, server)
	}
	return normalized
}

func cloneURI(dto URIRegisterDTO) *URIRegisterDTO {
	clone := dto
	return &clone
}

func withEventType(payload any, eventType string) any {
	body, err := json.Marshal(payload)
	if err != nil {
		return payload
	}
	var values map[string]any
	if err := json.Unmarshal(body, &values); err != nil {
		return payload
	}
	values["eventType"] = eventType
	return values
}

func encryptPassword(key string, iv string, password string) (string, error) {
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		return "", fmt.Errorf("shenyu: invalid AES secret key: %w", err)
	}
	if len(iv) != aes.BlockSize {
		return "", fmt.Errorf("shenyu: invalid AES secret iv length %d", len(iv))
	}

	plain := pkcs7Pad([]byte(password), aes.BlockSize)
	ciphertext := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, []byte(iv)).CryptBlocks(ciphertext, plain)
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}

func pkcs7Pad(plain []byte, blockSize int) []byte {
	padding := blockSize - len(plain)%blockSize
	padded := make([]byte, len(plain)+padding)
	copy(padded, plain)
	for i := len(plain); i < len(padded); i++ {
		padded[i] = byte(padding)
	}
	return padded
}
