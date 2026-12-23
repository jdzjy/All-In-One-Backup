package playback

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"litepan/internal/domain"
)

const (
	ProbeTimeout      = 10 * time.Second
	ProbeMaxRedirects = 5
)

type ProbeAttempt struct {
	Method    string `json:"method"`
	Status    int    `json:"status,omitempty"`
	ElapsedMS int64  `json:"elapsed_ms"`
	OK        bool   `json:"ok"`
	Error     string `json:"error,omitempty"`
}

type ProbeHTTP struct {
	Attempted     bool           `json:"attempted"`
	OK            bool           `json:"ok"`
	Method        string         `json:"method,omitempty"`
	Status        int            `json:"status,omitempty"`
	ElapsedMS     int64          `json:"elapsed_ms,omitempty"`
	ContentType   string         `json:"content_type,omitempty"`
	ContentLength int64          `json:"content_length,omitempty"`
	ContentRange  string         `json:"content_range,omitempty"`
	AcceptRanges  string         `json:"accept_ranges,omitempty"`
	Error         string         `json:"error,omitempty"`
	Attempts      []ProbeAttempt `json:"attempts,omitempty"`
}

type ProbeResult struct {
	OK             bool      `json:"ok"`
	FileID         string    `json:"file_id"`
	FileName       string    `json:"file_name,omitempty"`
	FileSize       int64     `json:"file_size,omitempty"`
	PlaybackAction string    `json:"playback_action"`
	Reason         string    `json:"reason"`
	TargetHost     string    `json:"target_host,omitempty"`
	Probe          ProbeHTTP `json:"probe"`
}

// Probe 解析一次播放地址并做只读探测；不改变正常播放路由，也不缓存探测结果。
func (s *Service) Probe(ctx context.Context, accountID int64, fileID, ua string) (ProbeResult, error) {
	res, err := s.Resolve(ctx, accountID, fileID, ua, false, true)
	if err != nil {
		return ProbeResult{}, err
	}
	if res.File.IsDir {
		return ProbeResult{}, domain.Errorf(domain.CodeValidation, "不能探测目录")
	}
	if res.Link.LocalPath != "" {
		return ProbeResult{
			OK:             true,
			FileID:         fileID,
			FileName:       res.File.Name,
			FileSize:       res.File.Size,
			PlaybackAction: "local",
			Reason:         "内容位于本机文件，直接本地读取",
		}, nil
	}
	action := PickAction(res.Mode, res.Link, Intent{})
	result := ProbeResult{
		FileID:         fileID,
		FileName:       res.File.Name,
		FileSize:       res.File.Size,
		PlaybackAction: "proxy",
	}
	switch action {
	case ActionRedirect:
		result.PlaybackAction = "redirect"
		result.Reason = "当前播放会 302 跳转到上游直链"
	default:
		if res.Link.ForceProxy {
			result.Reason = "链接标记为只能经 LitePan 代理"
		} else {
			result.Reason = "当前播放会经 LitePan Range 代理"
		}
	}
	if strings.TrimSpace(res.Link.URL) == "" {
		result.OK = true
		return result, nil
	}
	if parsed, parseErr := url.Parse(res.Link.URL); parseErr == nil {
		result.TargetHost = parsed.Host
	}
	result.Probe = s.probeLink(ctx, res.Link, ua)
	result.OK = result.Probe.OK
	return result, nil
}

func (s *Service) probeLink(ctx context.Context, link domain.DownloadInfo, ua string) ProbeHTTP {
	probeCtx, cancel := context.WithTimeout(ctx, ProbeTimeout)
	defer cancel()

	client := *s.upstreamClient(link)
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > ProbeMaxRedirects {
			return errTooManyRedirects
		}
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return errUnsupportedRedirect
		}
		return stripRedirectReferer(req, via)
	}
	out := ProbeHTTP{Attempted: true}
	head, err, elapsed := s.probeRequest(probeCtx, &client, http.MethodHead, link, ua, "")
	out.Attempts = append(out.Attempts, attemptOf(http.MethodHead, head, err, elapsed))
	if err == nil && head != nil && head.StatusCode >= 200 && head.StatusCode < 300 {
		fillProbe(&out, head)
		return out
	}
	if err == nil && head != nil && (head.StatusCode == http.StatusMethodNotAllowed || head.StatusCode == http.StatusNotImplemented) {
		get, getErr, getElapsed := s.probeRequest(probeCtx, &client, http.MethodGet, link, ua, "bytes=0-0")
		out.Attempts = append(out.Attempts, attemptOf(http.MethodGet, get, getErr, getElapsed))
		if getErr == nil && get != nil && get.StatusCode >= 200 && get.StatusCode < 300 {
			fillProbe(&out, get)
			return out
		}
		out.Error = "探测请求未成功"
		if getErr != nil {
			out.Error = probeErrorText(getErr)
		} else if get != nil {
			out.Status = get.StatusCode
			out.Method = http.MethodGet
		}
		return out
	}
	out.Error = probeErrorText(err)
	if head != nil {
		out.Status = head.StatusCode
		out.Method = http.MethodHead
		out.ElapsedMS = out.Attempts[0].ElapsedMS
	}
	return out
}

var (
	errTooManyRedirects    = errors.New("too many redirects")
	errUnsupportedRedirect = errors.New("unsupported redirect scheme")
	errProbeRequestBuild   = errors.New("bad probe request")
)

func (s *Service) probeRequest(ctx context.Context, client *http.Client, method string, link domain.DownloadInfo, ua, rangeHeader string) (*http.Response, error, int64) {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, method, link.URL, nil)
	if err != nil {
		return nil, errProbeRequestBuild, time.Since(start).Milliseconds()
	}
	for key, values := range link.Headers {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	if strings.TrimSpace(ua) != "" {
		req.Header.Set("User-Agent", ua)
	}
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Del("If-Range")
	if rangeHeader != "" {
		req.Header.Set("Range", rangeHeader)
	} else {
		req.Header.Del("Range")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err, time.Since(start).Milliseconds()
	}
	if method == http.MethodGet {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	}
	_ = resp.Body.Close()
	return resp, nil, time.Since(start).Milliseconds()
}

func fillProbe(out *ProbeHTTP, resp *http.Response) {
	out.OK = true
	out.Method = out.Attempts[len(out.Attempts)-1].Method
	out.Status = resp.StatusCode
	out.ElapsedMS = out.Attempts[len(out.Attempts)-1].ElapsedMS
	out.ContentLength = resp.ContentLength
	out.ContentRange = resp.Header.Get("Content-Range")
	out.AcceptRanges = resp.Header.Get("Accept-Ranges")
	out.ContentType = resp.Header.Get("Content-Type")
	out.Error = ""
}

func attemptOf(method string, resp *http.Response, err error, elapsed int64) ProbeAttempt {
	attempt := ProbeAttempt{
		Method: method, ElapsedMS: elapsed,
		OK: err == nil && resp != nil && resp.StatusCode >= 200 && resp.StatusCode < 300,
	}
	if resp != nil {
		attempt.Status = resp.StatusCode
	}
	if err != nil {
		attempt.Error = probeErrorText(err)
	}
	return attempt
}

func probeErrorText(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "探测超时"
	}
	if errors.Is(err, context.Canceled) {
		return "探测已取消"
	}
	if errors.Is(err, errTooManyRedirects) {
		return "重定向次数过多"
	}
	if errors.Is(err, errUnsupportedRedirect) {
		return "不支持的跳转协议"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "探测超时"
	}
	return "网络请求失败"
}
