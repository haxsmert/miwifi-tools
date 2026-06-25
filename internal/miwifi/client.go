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

// miwifiPublicKey 是 MiWiFi 登录密码哈希用的固定公钥(各型号通用,充当盐)。
// 社区逆向确认:密码 = algo(nonce + algo(明文 + 此 key)),algo 由固件决定。
const miwifiPublicKey = "a2ffa5c9be07488bbb04a3a47d3c5f6a"

type Client struct {
	baseURL  string
	http     *http.Client
	stok     string
	password string // 仅内存,用于 stok 失效自动重登
	nowFn    func() int64
	randFn   func() int
}

func NewClient(baseURL string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    &http.Client{Timeout: 8 * time.Second},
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

var devIDRe = regexp.MustCompile(`deviceId\s*[:=]\s*'([^']*)'`)

// extractMAC 从登录页 HTML 尽力提取 deviceId(MAC)。取不到返回空串——
// nonce 里的 deviceId 只是盐(服务端用我们发送的 nonce 重算),可省略。
func extractMAC(html string) string {
	if m := devIDRe.FindStringSubmatch(html); len(m) == 2 {
		return m[1]
	}
	return ""
}

func algoName(a HashAlgo) string {
	if a == SHA256 {
		return "sha256"
	}
	return "sha1"
}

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

// fetchMAC 尽力从登录页拿 deviceId(MAC);任何失败都返回空串、不报错。
func (c *Client) fetchMAC() string {
	resp, err := c.http.Get(c.baseURL + "/cgi-bin/luci/web")
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return extractMAC(string(body))
}

// fetchEncryptMode 读 init_info 的 newEncryptMode 决定哈希算法:
// newEncryptMode != 0 → SHA256(新固件),否则 SHA1。
// known=false 表示探测不到(请求失败或字段缺失),由 Login 用回退兜底;raw 供诊断。
func (c *Client) fetchEncryptMode() (algo HashAlgo, raw string, known bool) {
	resp, err := c.http.Get(c.baseURL + "/cgi-bin/luci/api/xqsystem/init_info")
	if err != nil {
		return SHA1, "", false
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var probe struct {
		NewEncryptMode *int `json:"newEncryptMode"`
	}
	if err := json.Unmarshal(body, &probe); err != nil || probe.NewEncryptMode == nil {
		return SHA1, string(body), false
	}
	if *probe.NewEncryptMode != 0 {
		return SHA256, string(body), true
	}
	return SHA1, string(body), true
}

// Login 登录路由器换取 stok。算法由 init_info 的 newEncryptMode 决定,密码用固定
// 公钥哈希;先用探测到的算法,被拒再回退另一种兜底。两种都失败时返回富诊断错误。
func (c *Client) Login(password string) error {
	primary, initRaw, _ := c.fetchEncryptMode()
	mac := c.fetchMAC()

	other := SHA1
	if primary == SHA1 {
		other = SHA256
	}

	var responses []string
	for _, a := range []HashAlgo{primary, other} {
		nonce := BuildNonce(mac, c.nowFn(), c.randFn())
		hashed := HashPassword(password, miwifiPublicKey, nonce, a)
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
		body, rerr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if rerr != nil {
			return fmt.Errorf("读取登录响应失败: %w", rerr)
		}
		if stok := extractStok(string(body)); stok != "" {
			c.stok = stok
			c.password = password
			return nil
		}
		responses = append(responses, fmt.Sprintf("[%s] %s", algoName(a), strings.TrimSpace(string(body))))
	}
	return fmt.Errorf("登录失败,密码或算法均不被接受(优先尝试 %s,已回退另一种)。响应: %s ‖ init_info: %.200s",
		algoName(primary), strings.Join(responses, " ; "), strings.TrimSpace(initRaw))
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
