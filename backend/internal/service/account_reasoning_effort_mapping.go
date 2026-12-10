package service

import (
	"context"
	"net/http"

	"github.com/tidwall/sjson"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// OmittedReasoningEffort is both the default account rule source and the
// usage-log marker distinguishing an omitted request from legacy NULL rows.
const OmittedReasoningEffort = "-"

const accountReasoningEffortMappingKey = "reasoning_effort_mapping"

func (a *Account) hasReasoningEffortMapping() bool {
	if a == nil || !a.IsOpenAIApiKey() {
		return false
	}
	switch rules := a.Credentials[accountReasoningEffortMappingKey].(type) {
	case map[string]any:
		return len(rules) > 0
	case map[string]string:
		return len(rules) > 0
	default:
		return false
	}
}

func validateAccountReasoningEffortMapping(platform, accountType string, credentials map[string]any) error {
	raw, exists := credentials[accountReasoningEffortMappingKey]
	if !exists {
		return nil
	}
	invalid := func(message string) error {
		return infraerrors.BadRequest("INVALID_REASONING_EFFORT_MAPPING", message)
	}
	if platform != PlatformOpenAI || accountType != AccountTypeAPIKey {
		return invalid("reasoning_effort_mapping requires an OpenAI API key account")
	}
	mapping := stringMappingFromRaw(raw)
	switch entries := raw.(type) {
	case map[string]string:
	case map[string]any:
		if len(entries) != len(mapping) {
			return invalid("reasoning_effort_mapping values must be strings")
		}
	default:
		return invalid("reasoning_effort_mapping must be an object")
	}
	for source, target := range mapping {
		if source == "" || (source != OmittedReasoningEffort && normalizeReasoningEffortMappingSource(source) != source) ||
			target == "" || normalizeReasoningEffortMappingSource(target) != target {
			return invalid("reasoning_effort_mapping requires canonical effort levels")
		}
	}
	return nil
}

func (a *Account) defaultReasoningEffort() string {
	if a == nil || !a.IsOpenAIApiKey() {
		return ""
	}
	var target string
	switch rules := a.Credentials[accountReasoningEffortMappingKey].(type) {
	case map[string]any:
		target, _ = rules[OmittedReasoningEffort].(string)
	case map[string]string:
		target = rules[OmittedReasoningEffort]
	}
	return normalizeReasoningEffortMappingSource(target)
}

// Account defaults apply to the client's omission even when the Messages
// bridge has already supplied its own effort for the outbound protocol.
func applyMessagesReasoningEffortPolicy(ctx context.Context, account *Account, body []byte, explicit bool, effortPath string) ([]byte, bool, error) {
	groupBody, changed, err := ApplyOpenAIReasoningEffortPolicyFromContext(ctx, body)
	if err != nil || len(groupBody) == 0 {
		return groupBody, changed, err
	}
	var policy openAIReasoningEffortPolicy
	if ctx != nil {
		policy, _ = ctx.Value(openAIReasoningEffortPolicyContextKey{}).(openAIReasoningEffortPolicy)
	}
	if !explicit {
		target := account.defaultReasoningEffort()
		if target == "" || changed {
			return groupBody, changed, nil
		}
		mapped, err := setDefaultReasoningEffort(groupBody, effortPath, target, policy.accountMaxEffort, policy.overLimit)
		return mapped, err == nil, err
	}
	mapped, err := mapAccountReasoningEffort(groupBody, account, policy.maxEffort, policy.overLimit, effortPath)
	return mapped, changed || &mapped[0] != &groupBody[0], err
}

func mapHTTPAccountReasoningEffort(c *gin.Context, account *Account, body []byte, effortPath string, writeError func(*gin.Context, int, string, string)) ([]byte, error) {
	if !account.hasReasoningEffortMapping() {
		return body, nil
	}
	var maxEffort, overLimit string
	if c != nil {
		if group := apiKeyGroup(getAPIKeyFromContext(c)); group != nil {
			maxEffort, overLimit = group.MaxReasoningEffort, group.MaxReasoningEffortOverLimit
		}
	}
	mapped, err := mapAccountReasoningEffort(body, account, maxEffort, overLimit, effortPath)
	if err != nil {
		MarkOpsClientBusinessLimited(c, OpsClientBusinessLimitedReasonLocalPolicyDenied)
		writeError(c, http.StatusForbidden, "permission_error", err.Error())
	}
	return mapped, err
}

// Rewrite explicit effort fields in wire order. Each value is read from the
// original body, including Responses input updates, so rules never cascade and
// the scheduler can retry the same request with a different account.
func mapAccountReasoningEffort(body []byte, account *Account, maxEffort, overLimit, effortPath string) ([]byte, error) {
	if account == nil || !account.IsOpenAIApiKey() {
		return body, nil
	}
	mapping := stringMappingFromRaw(account.Credentials[accountReasoningEffortMappingKey])
	if len(mapping) == 0 {
		return body, nil
	}
	var output []byte
	var policyErr error
	offset := 0
	hasEffort := false
	replace := func(field gjson.Result) {
		hasEffort = hasEffort || field.Exists()
		if field.Type != gjson.String {
			return
		}
		source := normalizeReasoningEffortMappingSource(field.Str)
		target := mapping[source]
		if source == "none" && target == "" {
			target = mapping[OmittedReasoningEffort]
		}
		if target == "" || target == field.Str || normalizeReasoningEffortMappingSource(target) != target {
			return
		}
		target, policyErr = cappedAccountReasoningEffort(target, maxEffort, overLimit)
		if policyErr != nil {
			return
		}
		if output == nil {
			output = make([]byte, 0, len(body)+len(target))
		}
		output = append(output, body[offset:field.Index]...)
		output = append(output, '"')
		output = append(output, target...)
		output = append(output, '"')
		offset = field.Index + len(field.Raw)
	}
	root := parseRawJSONView(body)
	if !root.IsObject() {
		return body, nil
	}
	root.ForEach(func(key, value gjson.Result) bool {
		switch key.Str {
		case "reasoning", "output_config":
			replace(value.Get("effort"))
		case "reasoning_effort":
			replace(value)
		case "input":
			if value.IsArray() {
				value.ForEach(func(_, item gjson.Result) bool {
					if item.Get("type").Str == responsesConfigurationUpdate {
						replace(item.Get("reasoning.effort"))
					}
					return policyErr == nil
				})
			}
		}
		return policyErr == nil
	})
	if !hasEffort && effortPath != "" && mapping[OmittedReasoningEffort] != "" {
		if parent := root.Get("reasoning"); effortPath == "reasoning.effort" && parent.Exists() && parent.Type != gjson.Null && !parent.IsObject() {
			return body, nil
		}
		return setDefaultReasoningEffort(body, effortPath, account.defaultReasoningEffort(), maxEffort, overLimit)
	}
	if output == nil || policyErr != nil {
		return body, policyErr
	}
	return append(output, body[offset:]...), nil
}

func cappedAccountReasoningEffort(target, maxEffort, overLimit string) (string, error) {
	maxRank, hasMax := reasoningEffortRank(maxEffort)
	if rank, ok := reasoningEffortRank(target); hasMax && ok && rank > maxRank {
		if overLimit == ReasoningEffortOverLimitDeny {
			return "", &ReasoningEffortOverLimitError{Requested: target, Max: maxEffort}
		}
		return NormalizeMaxReasoningEffort(maxEffort), nil
	}
	return target, nil
}

func setDefaultReasoningEffort(body []byte, path, target, maxEffort, overLimit string) ([]byte, error) {
	if target == "" {
		return body, nil
	}
	target, err := cappedAccountReasoningEffort(target, maxEffort, overLimit)
	if err != nil {
		return body, err
	}
	return sjson.SetBytes(body, path, target)
}

// The mapper keeps the original slice for a miss. Avoid another large JSON
// scan on accounts and requests that did not apply any rule.
type mappedEffortFields struct {
	nested, flat bool
}

func changedEffortFields(before, after []byte) mappedEffortFields {
	if len(before) == 0 || len(after) == 0 || &before[0] == &after[0] {
		return mappedEffortFields{}
	}
	return mappedEffortFields{
		nested: gjson.GetBytes(before, "reasoning.effort").Str != gjson.GetBytes(after, "reasoning.effort").Str,
		flat:   gjson.GetBytes(before, "reasoning_effort").Str != gjson.GetBytes(after, "reasoning_effort").Str,
	}
}

// Prefer the explicit wire value (including the last configuration_update)
// when auditing an account with effort overrides. Older inference paths also
// derive effort from model suffixes and collapse max to xhigh on some models.
func (a *Account) forwardedReasoningEffort(body []byte, fallback *string) *string {
	if a.hasReasoningEffortMapping() {
		if actual := normalizeReasoningEffortMappingSource(explicitRequestedReasoningEffortFromBody(body)); actual != "" {
			return &actual
		}
	}
	return fallback
}
