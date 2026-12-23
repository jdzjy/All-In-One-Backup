package api

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"

	"litepan/internal/apikey"
	"litepan/internal/buildinfo"
	"litepan/internal/domain"
	"litepan/internal/playback"
	"litepan/internal/plugin"
)

type openAccess struct {
	Kind          string
	Scopes        []string
	PluginID      string
	PluginName    string
	PluginVersion string
}

func (a openAccess) hasScope(scope string) bool {
	for _, granted := range a.Scopes {
		if granted == scope {
			return true
		}
	}
	return false
}

type openAccessKey struct{}

func openAccessFromContext(ctx context.Context) openAccess {
	access, _ := ctx.Value(openAccessKey{}).(openAccess)
	return access
}

func (h *Handler) authenticateOpenRequest(r *http.Request) (openAccess, error) {
	raw, err := apikey.ParseBearerHeader(apiKeyAuthHeader(r))
	if err != nil {
		return openAccess{}, domain.Errorf(domain.CodeAdminAuthRequired, "缺少或无效的 API Key")
	}
	var pluginErr error
	if h.plugins != nil {
		principal, authErr := h.plugins.Authenticate(raw)
		if authErr == nil {
			return openAccess{
				Kind:          "plugin",
				Scopes:        append([]string(nil), principal.Scopes...),
				PluginID:      principal.PluginID,
				PluginName:    principal.Name,
				PluginVersion: principal.Version,
			}, nil
		}
		var appErr *domain.AppError
		if errors.As(authErr, &appErr) && appErr.Code == domain.CodePermissionDenied {
			return openAccess{}, authErr
		}
		pluginErr = authErr
	}
	if h.apiKeys != nil {
		legacyErr := h.apiKeys.ValidateReadonly(r.Context(), raw)
		if legacyErr == nil {
			return openAccess{
				Kind:   "api_key",
				Scopes: []string{"accounts.read", "files.read"},
			}, nil
		}
		return openAccess{}, legacyErr
	}
	if pluginErr != nil {
		return openAccess{}, domain.Errorf(domain.CodeAdminAuthRequired, "缺少或无效的 API Key")
	}
	return openAccess{}, domain.Errorf(domain.CodeAdminAuthRequired, "缺少或无效的 API Key")
}

func (h *Handler) requireOpenScope(scope string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			access, err := h.authenticateOpenRequest(r)
			if err != nil {
				if appErr, ok := domain.AsAppError(err); ok && appErr.Code == domain.CodeAdminAuthRequired {
					w.Header().Set("WWW-Authenticate", "Bearer")
				}
				writeErr(w, err)
				return
			}
			if scope != "" && !access.hasScope(scope) {
				writeErr(w, domain.Errorf(domain.CodePermissionDenied, "缺少权限：%s", scope))
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), openAccessKey{}, access)))
		})
	}
}

type openV1Meta struct {
	HostVersion   string           `json:"host_version"`
	APIVersion    int              `json:"api_version"`
	GrantedScopes []string         `json:"granted_scopes"`
	Client        openV1MetaClient `json:"client"`
	Limits        openV1MetaLimits `json:"limits"`
}

type openV1MetaClient struct {
	Kind    string `json:"kind"`
	ID      string `json:"id,omitempty"`
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
}

type openV1MetaLimits struct {
	ProbeTimeoutSeconds int `json:"probe_timeout_seconds"`
	ProbeMaxRedirects   int `json:"probe_max_redirects"`
}

func (h *Handler) openV1Meta(w http.ResponseWriter, r *http.Request) {
	access := openAccessFromContext(r.Context())
	scopes := append([]string(nil), access.Scopes...)
	sort.Strings(scopes)
	writeOK(w, openV1Meta{
		HostVersion:   buildinfo.Version,
		APIVersion:    plugin.APIVersion,
		GrantedScopes: scopes,
		Client: openV1MetaClient{
			Kind: access.Kind, ID: access.PluginID, Name: access.PluginName, Version: access.PluginVersion,
		},
		Limits: openV1MetaLimits{
			ProbeTimeoutSeconds: int(playback.ProbeTimeout.Seconds()),
			ProbeMaxRedirects:   playback.ProbeMaxRedirects,
		},
	})
}

type openPlaybackProbeRequest struct {
	AccountID int64  `json:"account_id"`
	FileID    string `json:"file_id"`
	UserAgent string `json:"user_agent"`
}

func (h *Handler) openPlaybackProbe(w http.ResponseWriter, r *http.Request) {
	if h.playback == nil || h.accountSvc == nil {
		writeErr(w, domain.Errorf(domain.CodeNotImplement, "播放探测服务不可用"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var req openPlaybackProbeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	if req.AccountID <= 0 {
		writeErr(w, domain.Errorf(domain.CodeValidation, "account_id 必须是正整数"))
		return
	}
	req.FileID = strings.TrimSpace(req.FileID)
	if req.FileID == "" {
		writeErr(w, domain.Errorf(domain.CodeValidation, "缺少 file_id"))
		return
	}
	if err := h.accountSvc.RequireActive(r.Context(), req.AccountID); err != nil {
		writeOpenReadError(w, err)
		return
	}
	ua := strings.TrimSpace(req.UserAgent)
	if ua == "" {
		ua = r.UserAgent()
	}
	if len(ua) > 512 || strings.ContainsAny(ua, "\r\n") {
		writeErr(w, domain.Errorf(domain.CodeValidation, "user_agent 不合法"))
		return
	}
	result, err := h.playback.Probe(r.Context(), req.AccountID, req.FileID, ua)
	if err != nil {
		writeOpenReadError(w, err)
		return
	}
	writeOK(w, result)
}
