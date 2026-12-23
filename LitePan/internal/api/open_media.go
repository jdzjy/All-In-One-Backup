package api

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"litepan/internal/domain"
	"litepan/internal/mediaorganize/rules"
)

// openMediaParseName 复用目录整理的识别规则，供插件和外部调用方解析单个文件名或目录名。
func (h *Handler) openMediaParseName(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		writeErr(w, domain.Errorf(domain.CodeValidation, "缺少 name"))
		return
	}
	if utf8.RuneCountInString(name) > 1024 {
		writeErr(w, domain.Errorf(domain.CodeValidation, "name 不能超过 1024 个字符"))
		return
	}
	if strings.ContainsAny(name, "/\\\x00") {
		writeErr(w, domain.Errorf(domain.CodeValidation, "name 只能是单个文件名或目录名"))
		return
	}
	kind := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("kind")))
	var parsed rules.ParsedMedia
	switch kind {
	case "", "file":
		parsed = rules.ParseFilenameStrict(name)
	case "dir", "directory":
		parsed = rules.ParseDirName(name)
	default:
		writeErr(w, domain.Errorf(domain.CodeValidation, "kind 只能是 file 或 dir"))
		return
	}
	writeOK(w, rules.NormalizeParsedMedia(parsed).ToMap())
}
