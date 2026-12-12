package service

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/cespare/xxhash/v2"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const (
	maxDistillationExplicitUserLen = 256
	maxDistillationTemplateScanLen = 8192

	distillationFingerprintGinContextKey = "sub2api.distillation.client_fingerprint"
)

var (
	distillationVolatileUUIDPattern = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	distillationVolatileDatePattern = regexp.MustCompile(`\b20\d{2}[-/]\d{1,2}[-/]\d{1,2}(?:[T\s]\d{1,2}:\d{2}(?::\d{2})?(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2})?)?\b`)
	distillationVolatileHexPattern  = regexp.MustCompile(`(?i)\b[0-9a-f]{24,}\b`)

	distillationExplicitEndUserHeaders = []string{
		"X-Sub2API-End-User",
		"X-End-User-Id",
		"X-Customer-Id",
	}
)

// DistillationClientFingerprint identifies a specific downstream end-user or batch template
// behind an account / relay station without storing raw prompt payloads.
type DistillationClientFingerprint struct {
	Fingerprint string
	Source      string
}

type DistillationFingerprintInput struct {
	Protocol        string
	Endpoint        string
	Model           string
	UserAgent       string
	ExplicitSession string
	EndUserHeader   string
	Body            []byte
}

func WithDistillationClientFingerprint(ctx context.Context, fp DistillationClientFingerprint) context.Context {
	if ctx == nil || strings.TrimSpace(fp.Fingerprint) == "" {
		return ctx
	}
	ctx = context.WithValue(ctx, ctxkey.DistillationFingerprint, strings.TrimSpace(fp.Fingerprint))
	ctx = context.WithValue(ctx, ctxkey.DistillationFingerprintSource, strings.TrimSpace(fp.Source))
	return ctx
}

func DistillationClientFingerprintFromContext(ctx context.Context) (DistillationClientFingerprint, bool) {
	if ctx == nil {
		return DistillationClientFingerprint{}, false
	}
	fp, _ := ctx.Value(ctxkey.DistillationFingerprint).(string)
	fp = strings.TrimSpace(fp)
	if fp == "" {
		return DistillationClientFingerprint{}, false
	}
	src, _ := ctx.Value(ctxkey.DistillationFingerprintSource).(string)
	return DistillationClientFingerprint{
		Fingerprint: fp,
		Source:      strings.TrimSpace(src),
	}, true
}

func AttachDistillationFingerprintToGin(c *gin.Context, fp DistillationClientFingerprint) {
	if c == nil || strings.TrimSpace(fp.Fingerprint) == "" {
		return
	}
	c.Set(distillationFingerprintGinContextKey, fp)
	if c.Request != nil {
		c.Request = c.Request.WithContext(WithDistillationClientFingerprint(c.Request.Context(), fp))
	}
}

func DistillationFingerprintFromGin(c *gin.Context) (DistillationClientFingerprint, bool) {
	if c == nil {
		return DistillationClientFingerprint{}, false
	}
	if v, ok := c.Get(distillationFingerprintGinContextKey); ok {
		if fp, ok := v.(DistillationClientFingerprint); ok && fp.Fingerprint != "" {
			return fp, true
		}
	}
	if c.Request != nil {
		return DistillationClientFingerprintFromContext(c.Request.Context())
	}
	return DistillationClientFingerprint{}, false
}

func ExtractDistillationClientFingerprint(c *gin.Context, protocol, model string, body []byte) DistillationClientFingerprint {
	var endpoint, ua, explicitSession, endUserHeader string
	if c != nil {
		ua = c.GetHeader("User-Agent")
		explicitSession = ExtractClientSessionID(c)
		if c.Request != nil && c.Request.URL != nil {
			endpoint = c.Request.URL.Path
		}
		for _, h := range distillationExplicitEndUserHeaders {
			if val := sanitizeDistillationExplicitUser(c.GetHeader(h)); val != "" {
				endUserHeader = val
				break
			}
		}
	}
	return ExtractDistillationClientFingerprintFromInput(DistillationFingerprintInput{
		Protocol:        protocol,
		Endpoint:        endpoint,
		Model:           model,
		UserAgent:       ua,
		ExplicitSession: explicitSession,
		EndUserHeader:   endUserHeader,
		Body:            body,
	})
}

func shouldSkipDistillationFingerprint(protocol, endpoint string) bool {
	switch strings.ToLower(strings.TrimSpace(protocol)) {
	case ContentModerationProtocolOpenAIImages, "openai_embeddings", "openai_alpha_search":
		return true
	}
	ep := strings.ToLower(strings.TrimSpace(endpoint))
	if ep == "" {
		return false
	}
	if strings.HasSuffix(ep, "/count_tokens") ||
		strings.HasSuffix(ep, "/input_tokens") ||
		strings.Contains(ep, ":counttokens") ||
		strings.Contains(ep, "/embeddings") ||
		strings.Contains(ep, "/images/") ||
		strings.Contains(ep, "/audio/") ||
		strings.Contains(ep, "/videos") {
		return true
	}
	return false
}

// ExtractDistillationClientFingerprintFromInput computes a 3-layer sub-terminal fingerprint:
//  1. Layer 1 (explicit_user -> "usr:<16hex>"): downstream end-user ID (`metadata.user_id` device/user, OpenAI `user` / `safety_identifier`, or explicit end-user header)
//  2. Layer 2 (template      -> "tpl:<16hex>"): normalized System/Developer prompt + Tools skeleton + Structured Output schema
//  3. Layer 3 (multi_turn    -> "conv:<16hex>" or stateless_bucket -> "bare:<16hex>"): separates multi-turn conversations from bare stateless single-turn batch calls
func ExtractDistillationClientFingerprintFromInput(in DistillationFingerprintInput) DistillationClientFingerprint {
	if shouldSkipDistillationFingerprint(in.Protocol, in.Endpoint) {
		return DistillationClientFingerprint{}
	}

	// Layer 1A: Explicit downstream end-user header
	if val := sanitizeDistillationExplicitUser(in.EndUserHeader); val != "" {
		return DistillationClientFingerprint{
			Fingerprint: formatDistillationHash("usr", "hdr:"+val),
			Source:      DistillationFPSourceExplicitUser,
		}
	}

	var root gjson.Result
	hasObjectRoot := false
	if len(in.Body) > 0 {
		root = openAIRequestPayloadView(in.Body)
		hasObjectRoot = root.Exists() && root.IsObject()
	}

	// Layer 1B: Body explicit sub-user identifiers (metadata.user_id / user / safety_identifier)
	if hasObjectRoot {
		if seed := extractExplicitBodySubUserSeed(root); seed != "" {
			return DistillationClientFingerprint{
				Fingerprint: formatDistillationHash("usr", seed),
				Source:      DistillationFPSourceExplicitUser,
			}
		}
	}

	// Layer 2: Task template skeleton (System / Developer instructions + Tools names + Response schema)
	if hasObjectRoot {
		if tplSeed := extractDistillationTemplateSeed(in.Protocol, root); tplSeed != "" {
			return DistillationClientFingerprint{
				Fingerprint: formatDistillationHash("tpl", tplSeed),
				Source:      DistillationFPSourceTemplate,
			}
		}
	}

	// Layer 3: Separate multi-turn / session-anchored conversations from bare single-turn stateless requests
	protocolNorm := strings.ToLower(strings.TrimSpace(in.Protocol))
	modelNorm := strings.ToLower(strings.TrimSpace(in.Model))
	if modelNorm == "" && hasObjectRoot {
		modelNorm = strings.ToLower(strings.TrimSpace(root.Get("model").String()))
	}
	uaNorm := NormalizeSessionUserAgent(in.UserAgent)

	isMultiTurn := strings.TrimSpace(in.ExplicitSession) != ""
	if !isMultiTurn && hasObjectRoot {
		isMultiTurn = detectMultiTurnOrAnchoredConversation(root)
	}
	if isMultiTurn {
		seed := fmt.Sprintf("p=%s|m=%s|ua=%s", protocolNorm, modelNorm, uaNorm)
		return DistillationClientFingerprint{
			Fingerprint: formatDistillationHash("conv", seed),
			Source:      DistillationFPSourceMultiTurn,
		}
	}

	stream := strings.Contains(strings.ToLower(in.Endpoint), "streamgeneratecontent")
	var maxTok, temp, effort string
	if hasObjectRoot {
		if s := root.Get("stream"); s.Exists() {
			stream = s.Bool()
		}
		maxTok = firstNonEmptyGJSONString(root, "max_tokens", "max_completion_tokens", "max_output_tokens", "generationConfig.maxOutputTokens")
		temp = firstNonEmptyGJSONString(root, "temperature", "generationConfig.temperature")
		effort = firstNonEmptyGJSONString(root, "reasoning_effort", "reasoning.effort", "thinking.type", "generationConfig.thinkingConfig.thinkingBudget")
	}

	bareSeed := fmt.Sprintf(
		"p=%s|m=%s|s=%s|ua=%s|mt=%s|t=%s|e=%s",
		protocolNorm,
		modelNorm,
		strconv.FormatBool(stream),
		uaNorm,
		maxTok,
		temp,
		strings.ToLower(effort),
	)
	return DistillationClientFingerprint{
		Fingerprint: formatDistillationHash("bare", bareSeed),
		Source:      DistillationFPSourceStatelessBucket,
	}
}

func formatDistillationHash(prefix, seed string) string {
	return fmt.Sprintf("%s:%016x", prefix, xxhash.Sum64String(seed))
}

func sanitizeDistillationExplicitUser(raw string) string {
	if !utf8.ValidString(raw) {
		return ""
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > maxDistillationExplicitUserLen {
		return ""
	}
	for _, r := range trimmed {
		if r < 0x20 || r == 0x7f {
			return ""
		}
	}
	return trimmed
}

func extractExplicitBodySubUserSeed(root gjson.Result) string {
	if metaUID := strings.TrimSpace(root.Get("metadata.user_id").String()); metaUID != "" {
		if parsed := ParseMetadataUserID(metaUID); parsed != nil && strings.TrimSpace(parsed.DeviceID) != "" {
			return "cc_dev:" + strings.ToLower(strings.TrimSpace(parsed.DeviceID)) + ":" + strings.ToLower(strings.TrimSpace(parsed.AccountUUID))
		}
		if clean := sanitizeDistillationExplicitUser(metaUID); clean != "" {
			return "meta_uid:" + clean
		}
	}
	if userVal := sanitizeDistillationExplicitUser(root.Get("user").String()); userVal != "" {
		return "oai_user:" + userVal
	}
	if safetyID := sanitizeDistillationExplicitUser(root.Get("safety_identifier").String()); safetyID != "" {
		return "safety_id:" + safetyID
	}
	return ""
}

func extractDistillationTemplateSeed(protocol string, root gjson.Result) string {
	sysText := extractDistillationSystemText(protocol, root)
	normSys := normalizeDistillationTemplateText(sysText)
	toolSig := extractDistillationToolsSignature(root)
	schemaSig := extractDistillationResponseSchemaSignature(root)

	if normSys == "" && toolSig == "" && schemaSig == "" {
		return ""
	}
	return "sys=" + normSys + "|tools=" + toolSig + "|schema=" + schemaSig
}

func extractDistillationSystemText(protocol string, root gjson.Result) string {
	var b strings.Builder
	appendCapped := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || b.Len() >= maxDistillationTemplateScanLen {
			return
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		remaining := maxDistillationTemplateScanLen - b.Len()
		if len(s) > remaining {
			s = s[:remaining]
		}
		b.WriteString(s)
	}

	// 1. Anthropic / generic "system" field (string or array of blocks)
	if sys := root.Get("system"); sys.Exists() {
		appendGJSONTextContent(sys, appendCapped)
	}

	// 2. OpenAI Responses "instructions" field
	if instr := root.Get("instructions"); instr.Exists() {
		appendGJSONTextContent(instr, appendCapped)
	}

	// 3. Gemini "systemInstruction" / "system_instruction"
	for _, key := range []string{"systemInstruction.parts", "system_instruction.parts"} {
		if parts := root.Get(key); parts.Exists() && parts.IsArray() {
			parts.ForEach(func(_, part gjson.Result) bool {
				appendCapped(part.Get("text").String())
				return b.Len() < maxDistillationTemplateScanLen
			})
		}
	}

	// 4. OpenAI Chat "messages" or Responses "input" entries with role == system | developer
	for _, arrKey := range []string{"messages", "input"} {
		arr := root.Get(arrKey)
		if !arr.Exists() || !arr.IsArray() {
			continue
		}
		arr.ForEach(func(_, item gjson.Result) bool {
			role := strings.ToLower(strings.TrimSpace(item.Get("role").String()))
			if role == "system" || role == "developer" {
				appendGJSONTextContent(item.Get("content"), appendCapped)
			}
			return b.Len() < maxDistillationTemplateScanLen
		})
	}

	return b.String()
}

func appendGJSONTextContent(node gjson.Result, emit func(string)) {
	if !node.Exists() {
		return
	}
	if node.Type == gjson.String {
		emit(node.String())
		return
	}
	if node.IsArray() {
		node.ForEach(func(_, elem gjson.Result) bool {
			if elem.Type == gjson.String {
				emit(elem.String())
			} else if elem.IsObject() {
				if txt := elem.Get("text"); txt.Exists() {
					emit(txt.String())
				} else if c := elem.Get("content"); c.Exists() && c.Type == gjson.String {
					emit(c.String())
				}
			}
			return true
		})
	}
}

func normalizeDistillationTemplateText(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if len(raw) > maxDistillationTemplateScanLen {
		raw = raw[:maxDistillationTemplateScanLen]
	}
	// Strip volatile UUIDs, timestamps, and long hex hashes so dynamic per-request traces
	// inside system prompts do not fragment template fingerprints.
	masked := distillationVolatileUUIDPattern.ReplaceAllString(raw, "<uuid>")
	masked = distillationVolatileDatePattern.ReplaceAllString(masked, "<ts>")
	masked = distillationVolatileHexPattern.ReplaceAllString(masked, "<hex>")

	var b strings.Builder
	b.Grow(len(masked))
	lastSpace := true
	for _, r := range masked {
		if unicode.IsSpace(r) {
			if !lastSpace {
				b.WriteByte(' ')
				lastSpace = true
			}
			continue
		}
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		b.WriteRune(r)
		lastSpace = false
	}
	return strings.TrimSpace(b.String())
}

func extractDistillationToolsSignature(root gjson.Result) string {
	names := make([]string, 0, 8)
	seen := make(map[string]struct{}, 8)
	addName := func(n string) {
		n = strings.ToLower(strings.TrimSpace(n))
		if n == "" {
			return
		}
		if _, ok := seen[n]; ok {
			return
		}
		seen[n] = struct{}{}
		names = append(names, n)
	}

	if tools := root.Get("tools"); tools.Exists() && tools.IsArray() {
		tools.ForEach(func(_, item gjson.Result) bool {
			if name := item.Get("name").String(); name != "" {
				addName(name)
			} else if fnName := item.Get("function.name").String(); fnName != "" {
				addName(fnName)
			} else if decls := item.Get("functionDeclarations"); decls.Exists() && decls.IsArray() {
				decls.ForEach(func(_, d gjson.Result) bool {
					addName(d.Get("name").String())
					return len(names) < 64
				})
			} else if tType := item.Get("type").String(); tType != "" {
				addName("type:" + tType)
			}
			return len(names) < 64
		})
	}
	if fns := root.Get("functions"); fns.Exists() && fns.IsArray() {
		fns.ForEach(func(_, item gjson.Result) bool {
			addName(item.Get("name").String())
			return len(names) < 64
		})
	}
	if len(names) == 0 {
		return ""
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

func extractDistillationResponseSchemaSignature(root gjson.Result) string {
	for _, path := range []string{"response_format", "text.format", "generationConfig.responseSchema"} {
		v := root.Get(path)
		if !v.Exists() {
			continue
		}
		if v.IsObject() {
			fmtType := strings.ToLower(strings.TrimSpace(v.Get("type").String()))
			if fmtType == "text" && !v.Get("json_schema").Exists() && !v.Get("schema").Exists() {
				continue
			}
		}
		raw := strings.TrimSpace(v.Raw)
		if len(raw) > 2048 {
			raw = raw[:2048]
		}
		return strings.Join(strings.Fields(strings.ToLower(raw)), "")
	}
	if mime := strings.ToLower(strings.TrimSpace(root.Get("generationConfig.responseMimeType").String())); mime != "" && mime != "text/plain" {
		return "mime:" + mime
	}
	return ""
}

func detectMultiTurnOrAnchoredConversation(root gjson.Result) bool {
	if strings.TrimSpace(root.Get("previous_response_id").String()) != "" {
		return true
	}
	if strings.TrimSpace(root.Get("prompt_cache_key").String()) != "" {
		return true
	}
	for _, key := range []string{"messages", "input", "contents"} {
		arr := root.Get(key)
		if !arr.Exists() || !arr.IsArray() {
			continue
		}
		nonSystemTurns := 0
		arr.ForEach(func(_, item gjson.Result) bool {
			role := strings.ToLower(strings.TrimSpace(item.Get("role").String()))
			if role != "system" && role != "developer" {
				nonSystemTurns++
			}
			return nonSystemTurns < 2
		})
		if nonSystemTurns >= 2 {
			return true
		}
	}
	return false
}

func firstNonEmptyGJSONString(root gjson.Result, paths ...string) string {
	for _, p := range paths {
		v := root.Get(p)
		if !v.Exists() || v.Type == gjson.Null {
			continue
		}
		s := strings.TrimSpace(v.String())
		if s != "" {
			return s
		}
	}
	return ""
}
