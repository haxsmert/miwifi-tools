package miwifi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Client struct {
	baseURL  string
	http     *http.Client
	stok     string
	password string // 仅内存,用于 stok 失效自动重登
	algo     HashAlgo
	nowFn    func() int64
	randFn   func() int
}

func NewClient(baseURL string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    &http.Client{Timeout: 8 * time.Second},
		algo:    SHA1,
		nowFn:   func() int64 { return time.Now().Unix() },
		randFn:  func() int { return int(time.Now().UnixNano() % 10000) },
	}
}

var stokRe = regexp.MustCompile(`stok=([^/]+)`)

func extractStok(rawURL string) string {
	m := stokRe.FindStringSubmatch(rawURL)
	if len(m) == 2 {
		return m[1]
	}
	return ""
}

var keyRe = regexp.MustCompile(`key\s*[:=]\s*'([^']*)'`)
var devIDRe = regexp.MustCompile(`deviceId\s*[:=]\s*'([^']*)'`)

// bodyIndicatesAuthFailure 仅检查响应顶层的 code 字段是否为 401(stok 失效)。
// 用结构体解码,只读顶层 code,不会被嵌套对象里的 "code":401 误判。
func bodyIndicatesAuthFailure(body []byte) bool {
	var probe struct {
		Code *int `json:"code"`
	}
	if err := json.Unmarshal(body, &probe); err != nil {
		return false // 非 JSON 或无 code → 不视为失效信号
	}
	return probe.Code != nil && *probe.Code == 401
}

func extractLoginParams(html string) (key, mac string) {
	if m := keyRe.FindStringSubmatch(html); len(m) == 2 {
		key = m[1]
	}
	if m := devIDRe.FindStringSubmatch(html); len(m) == 2 {
		mac = m[1]
	}
	return
}

func (c *Client) fetchLoginParams() (key, mac string, err error) {
	resp, err := c.http.Get(c.baseURL + "/cgi-bin/luci/web")
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", "", err
	}
	key, mac = extractLoginParams(string(body))
	if key == "" || mac == "" {
		return "", "", fmt.Errorf("登录页未找到 key/deviceId(真机字段可能不同,需联调): %.120s", string(body))
	}
	return key, mac, nil
}

func (c *Client) Login(password string) error {
	key, mac, err := c.fetchLoginParams()
	if err != nil {
		return err
	}
	nonce := BuildNonce(mac, c.nowFn(), c.randFn())
	hashed := HashPassword(password, key, nonce, c.algo)

	form := url.Values{
		"username": {"admin"},
		"password": {hashed},
		"logtype":  {"2"},
		"nonce":    {nonce},
	}
	resp, err := c.http.PostForm(c.baseURL+"/cgi-bin/luci/api/xqsystem/login", form)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("读取登录响应失败: %w", err)
	}

	// 响应形如 {"code":0,"url":".../;stok=XXX/..."}
	stok := extractStok(string(body))
	if stok == "" {
		return fmt.Errorf("登录失败,响应未含 stok: %s", string(body))
	}
	c.stok = stok
	c.password = password
	return nil
}

func (c *Client) endpoint(apiPath string) string {
	return fmt.Sprintf("%s/cgi-bin/luci/;stok=%s/api/%s", c.baseURL, c.stok, strings.TrimLeft(apiPath, "/"))
}

// Get 请求接口;若疑似 stok 失效(401 或返回 code=401)且有缓存密码,则重登一次重试。
func (c *Client) Get(apiPath string) ([]byte, error) {
	body, retry, err := c.doGet(apiPath)
	if err != nil {
		return nil, err
	}
	if retry && c.password != "" {
		if err := c.Login(c.password); err != nil {
			return nil, fmt.Errorf("stok 失效后重登失败: %w", err)
		}
		var stillFailing bool
		body, stillFailing, err = c.doGet(apiPath)
		if err != nil {
			return nil, err
		}
		if stillFailing {
			return nil, fmt.Errorf("重登后仍认证失败: %s", string(body))
		}
	}
	return body, nil
}

func (c *Client) doGet(apiPath string) (body []byte, needRelogin bool, err error) {
	resp, err := c.http.Get(c.endpoint(apiPath))
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	body, err = io.ReadAll(resp.Body)
	if err != nil {
		return nil, false, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return body, true, nil
	}
	// MiWiFi 失效常返回 {"code":401,...};只检查顶层 code,避免嵌套对象误判
	if bodyIndicatesAuthFailure(body) {
		return body, true, nil
	}
	return body, false, nil
}

func (c *Client) Status() (*Snapshot, error) {
	body, err := c.Get("misystem/status")
	if err != nil {
		return nil, err
	}
	return ParseStatus(body)
}

func (c *Client) DeviceList() ([]DeviceInfo, error) {
	body, err := c.Get("misystem/devicelist")
	if err != nil {
		return nil, err
	}
	return ParseDeviceList(body)
}

func (c *Client) Raw(apiPath string) ([]byte, error) {
	return c.Get(apiPath)
}
