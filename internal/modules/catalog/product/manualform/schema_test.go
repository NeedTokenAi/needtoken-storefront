package manualform

import (
	"errors"
	"testing"

	"github.com/dujiao-next/internal/shared/jsonmap"
)

func TestValidateAndNormalizeManualFormRequiredMissing(t *testing.T) {
	schema := jsonmap.JSON{
		"fields": []interface{}{
			map[string]interface{}{
				"key":      "name",
				"type":     "text",
				"required": true,
			},
		},
	}
	submission := jsonmap.JSON{}
	_, _, err := ValidateAndNormalize(schema, submission)
	if !errors.Is(err, ErrRequiredMissing) {
		t.Fatalf("expected ErrRequiredMissing, got %v", err)
	}
}

func TestValidateAndNormalizeManualFormTypeInvalid(t *testing.T) {
	schema := jsonmap.JSON{
		"fields": []interface{}{
			map[string]interface{}{
				"key":      "age",
				"type":     "number",
				"required": true,
			},
		},
	}
	submission := jsonmap.JSON{"age": map[string]interface{}{"value": 18}}
	_, _, err := ValidateAndNormalize(schema, submission)
	if !errors.Is(err, ErrTypeInvalid) {
		t.Fatalf("expected ErrTypeInvalid, got %v", err)
	}
}

func TestValidateAndNormalizeManualFormOptionInvalid(t *testing.T) {
	schema := jsonmap.JSON{
		"fields": []interface{}{
			map[string]interface{}{
				"key":      "province",
				"type":     "select",
				"required": true,
				"options":  []interface{}{"GD", "BJ"},
			},
		},
	}
	submission := jsonmap.JSON{"province": "SH"}
	_, _, err := ValidateAndNormalize(schema, submission)
	if !errors.Is(err, ErrOptionInvalid) {
		t.Fatalf("expected ErrOptionInvalid, got %v", err)
	}
}

func TestValidateAndNormalizeManualFormSuccess(t *testing.T) {
	schema := jsonmap.JSON{
		"fields": []interface{}{
			map[string]interface{}{
				"key":      "name",
				"type":     "text",
				"required": true,
				"max_len":  float64(20),
			},
			map[string]interface{}{
				"key":      "phone",
				"type":     "text",
				"required": true,
				"regex":    "^1[0-9]{10}$",
			},
			map[string]interface{}{
				"key":      "city",
				"type":     "select",
				"required": false,
				"options":  []interface{}{"shanghai", "beijing"},
			},
			map[string]interface{}{
				"key":      "count",
				"type":     "number",
				"required": true,
				"min":      float64(1),
				"max":      float64(99),
			},
		},
	}
	submission := jsonmap.JSON{
		"name":  " Alice ",
		"phone": "13800138000",
		"city":  "beijing",
		"count": float64(2),
	}

	normalizedSchema, normalizedSubmission, err := ValidateAndNormalize(schema, submission)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if _, ok := normalizedSchema["fields"]; !ok {
		t.Fatalf("normalized schema missing fields")
	}
	if normalizedSubmission["name"] != "Alice" {
		t.Fatalf("expected trimmed name Alice, got %v", normalizedSubmission["name"])
	}
	if normalizedSubmission["phone"] != "13800138000" {
		t.Fatalf("unexpected phone value: %v", normalizedSubmission["phone"])
	}
	if normalizedSubmission["city"] != "beijing" {
		t.Fatalf("unexpected city value: %v", normalizedSubmission["city"])
	}
	if normalizedSubmission["count"] != float64(2) {
		t.Fatalf("unexpected count value: %v", normalizedSubmission["count"])
	}
}

func TestParseManualFormSchemaInvalidRegex(t *testing.T) {
	schema := jsonmap.JSON{
		"fields": []interface{}{
			map[string]interface{}{
				"key":      "phone",
				"type":     "text",
				"required": true,
				"regex":    "[",
			},
		},
	}
	_, _, err := parseManualFormSchema(schema)
	if !errors.Is(err, ErrSchemaInvalid) {
		t.Fatalf("expected ErrSchemaInvalid, got %v", err)
	}
}

func TestValidateAndNormalizeManualFormEmailPhoneAndCheckbox(t *testing.T) {
	schema := jsonmap.JSON{
		"fields": []interface{}{
			map[string]interface{}{
				"key":      "contact_phone",
				"type":     "phone",
				"required": true,
			},
			map[string]interface{}{
				"key":      "contact_email",
				"type":     "email",
				"required": true,
			},
			map[string]interface{}{
				"key":      "tags",
				"type":     "checkbox",
				"required": false,
				"options":  []interface{}{"A", "B", "C"},
			},
		},
	}
	submission := jsonmap.JSON{
		"contact_phone": "+86 13800138000",
		"contact_email": "test@example.com",
		"tags":          []interface{}{"B", "A", "A"},
	}

	_, normalizedSubmission, err := ValidateAndNormalize(schema, submission)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	tags, ok := normalizedSubmission["tags"].([]string)
	if !ok {
		t.Fatalf("expected []string tags, got %T", normalizedSubmission["tags"])
	}
	if len(tags) != 2 || tags[0] != "A" || tags[1] != "B" {
		t.Fatalf("unexpected tags: %#v", tags)
	}
}

func TestValidateAndNormalizeManualFormKeepsRawText(t *testing.T) {
	schema := jsonmap.JSON{
		"fields": []interface{}{
			map[string]interface{}{
				"key":      "memo",
				"type":     "textarea",
				"required": true,
			},
		},
	}
	submission := jsonmap.JSON{
		"memo": "<script>alert(1)</script>",
	}

	_, normalizedSubmission, err := ValidateAndNormalize(schema, submission)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if normalizedSubmission["memo"] != "<script>alert(1)</script>" {
		t.Fatalf("expected raw memo to be stored unescaped, got: %v", normalizedSubmission["memo"])
	}
}

func TestParseManualFormSchemaKeepI18nMeta(t *testing.T) {
	schema := jsonmap.JSON{
		"fields": []interface{}{
			map[string]interface{}{
				"key":  "receiver_name",
				"type": "text",
				"label": map[string]interface{}{
					"zh-CN": "收件人",
					"en-US": "Receiver",
				},
				"placeholder": map[string]interface{}{
					"zh-CN": "请输入收件人",
				},
				"required": true,
			},
		},
	}

	normalizedSchema, _, err := ValidateAndNormalize(schema, jsonmap.JSON{"receiver_name": "Alice"})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	fields, ok := normalizedSchema["fields"].([]jsonmap.JSON)
	if !ok || len(fields) != 1 {
		t.Fatalf("unexpected normalized fields: %#v", normalizedSchema["fields"])
	}
	label, ok := fields[0]["label"].(jsonmap.JSON)
	if !ok || label["zh-CN"] != "收件人" {
		t.Fatalf("expected zh-CN label kept, got %#v", fields[0]["label"])
	}
}

func TestParseManualFormSchemaInvalidKeyFormat(t *testing.T) {
	schema := jsonmap.JSON{
		"fields": []interface{}{
			map[string]interface{}{
				"key":      "Receiver-Name",
				"type":     "text",
				"required": true,
			},
		},
	}

	_, _, err := parseManualFormSchema(schema)
	if !errors.Is(err, ErrSchemaInvalid) {
		t.Fatalf("expected ErrSchemaInvalid, got %v", err)
	}
}

func TestValidateAndNormalizeManualFormRegexLiteralPhone(t *testing.T) {
	schema := jsonmap.JSON{
		"fields": []interface{}{
			map[string]interface{}{
				"key":      "contact_phone",
				"type":     "phone",
				"required": true,
				"regex":    "/^1[0-9]{10}$/",
			},
		},
	}
	submission := jsonmap.JSON{
		"contact_phone": "13277745648",
	}

	_, normalizedSubmission, err := ValidateAndNormalize(schema, submission)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if normalizedSubmission["contact_phone"] != "13277745648" {
		t.Fatalf("unexpected phone value: %v", normalizedSubmission["contact_phone"])
	}
}

func TestValidateAndNormalizeManualFormRegexLiteralIgnoreCase(t *testing.T) {
	schema := jsonmap.JSON{
		"fields": []interface{}{
			map[string]interface{}{
				"key":      "code",
				"type":     "text",
				"required": true,
				"regex":    "/^abc$/i",
			},
		},
	}
	submission := jsonmap.JSON{
		"code": "ABC",
	}

	_, normalizedSubmission, err := ValidateAndNormalize(schema, submission)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if normalizedSubmission["code"] != "ABC" {
		t.Fatalf("unexpected code value: %v", normalizedSubmission["code"])
	}
}

func TestCollectTimingAndPostPayHelpers(t *testing.T) {
	defaultSchema := jsonmap.JSON{
		"fields": []interface{}{
			map[string]interface{}{
				"key":      "target_account_email",
				"type":     "email",
				"required": true,
			},
		},
	}
	if got := CollectTiming(defaultSchema); got != CollectTimingBeforePayment {
		t.Fatalf("expected default collect_timing=%s, got %q", CollectTimingBeforePayment, got)
	}
	if IsAfterPayment(defaultSchema) {
		t.Fatal("default schema must not be after_payment")
	}
	if NeedsPostPaySubmission(defaultSchema, nil, nil) {
		t.Fatal("before_payment schema must not need post-pay submission")
	}
	if got := ItemManualFormStatus(defaultSchema, nil, nil); got != StatusNotRequired {
		t.Fatalf("expected not_required for before_payment, got %q", got)
	}

	afterSchema := jsonmap.JSON{
		"collect_timing": "after_payment",
		"fields": []interface{}{
			map[string]interface{}{
				"key":                 "target_account_email",
				"type":                "email",
				"required":            true,
				"suggest_order_email": false,
			},
			map[string]interface{}{
				"key":      "fulfillment_note",
				"type":     "textarea",
				"required": false,
				"max_len":  300,
			},
		},
	}
	normalized, err := NormalizeSchema(afterSchema)
	if err != nil {
		t.Fatalf("NormalizeSchema after_payment failed: %v", err)
	}
	if got := CollectTiming(normalized); got != CollectTimingAfterPayment {
		t.Fatalf("expected after_payment, got %q", got)
	}
	if !IsAfterPayment(normalized) {
		t.Fatal("expected IsAfterPayment=true")
	}
	fields := normalized["fields"].([]jsonmap.JSON)
	if v, ok := fields[0]["suggest_order_email"].(bool); !ok || v {
		t.Fatalf("expected suggest_order_email=false preserved, got %#v", fields[0]["suggest_order_email"])
	}
	// 内存规范化后的 schema 必须能直接二次校验与 NeedsPostPaySubmission 判定
	if !NeedsPostPaySubmission(normalized, jsonmap.JSON{}, jsonmap.JSON{}) {
		t.Fatal("expected NeedsPostPaySubmission=true before submission")
	}
	if got := ItemManualFormStatus(normalized, jsonmap.JSON{}, jsonmap.JSON{}); got != StatusPendingBuyer {
		t.Fatalf("expected pending_buyer, got %q", got)
	}
	// 有提交时间戳标记即不再待填
	if NeedsPostPaySubmission(normalized, jsonmap.JSON{}, jsonmap.JSON{SKUSnapshotSubmittedAtKey: "2026-12-21T00:00:00Z"}) {
		t.Fatal("expected NeedsPostPaySubmission=false when manual_form_submitted_at is present")
	}
	if !HasSubmittedMarker(jsonmap.JSON{SKUSnapshotSubmittedAtKey: "2026-12-21T00:00:00Z"}) {
		t.Fatal("expected HasSubmittedMarker=true")
	}
	if HasSubmittedMarker(jsonmap.JSON{SKUSnapshotSubmittedAtKey: "   "}) {
		t.Fatal("blank submitted_at must not count as submitted marker")
	}
	// 无标记但提交值已有效通过校验时，不再待填
	_, normalizedSub, err := ValidateAndNormalize(normalized, jsonmap.JSON{"target_account_email": "buyer@example.com"})
	if err != nil {
		t.Fatalf("ValidateAndNormalize on normalized schema failed: %v", err)
	}
	if NeedsPostPaySubmission(normalized, normalizedSub, jsonmap.JSON{}) {
		t.Fatal("expected NeedsPostPaySubmission=false when valid submission exists")
	}
	if got := ItemManualFormStatus(normalized, normalizedSub, jsonmap.JSON{}); got != StatusSubmitted {
		t.Fatalf("expected submitted, got %q", got)
	}

	// 非法 collect_timing 与非 bool suggest_order_email 必须拒绝
	if _, err := NormalizeSchema(jsonmap.JSON{
		"collect_timing": "during_payment",
		"fields":         []interface{}{},
	}); !errors.Is(err, ErrSchemaInvalid) {
		t.Fatalf("expected ErrSchemaInvalid for invalid collect_timing, got %v", err)
	}
	if _, err := NormalizeSchema(jsonmap.JSON{
		"fields": []interface{}{
			map[string]interface{}{
				"key":                 "email",
				"type":                "email",
				"suggest_order_email": "yes",
			},
		},
	}); !errors.Is(err, ErrSchemaInvalid) {
		t.Fatalf("expected ErrSchemaInvalid for non-bool suggest_order_email, got %v", err)
	}

	// ResolveOrderManualFormStatus 聚合校验
	if got := ResolveOrderManualFormStatus(true, []string{StatusNotRequired, StatusPendingBuyer}); got != StatusPendingBuyer {
		t.Fatalf("expected pending_buyer in awaiting window, got %q", got)
	}
	if got := ResolveOrderManualFormStatus(false, []string{StatusPendingBuyer}); got != StatusNotRequired {
		t.Fatalf("expected not_required outside awaiting window, got %q", got)
	}
	if got := ResolveOrderManualFormStatus(true, []string{StatusNotRequired, StatusSubmitted}); got != StatusSubmitted {
		t.Fatalf("expected submitted, got %q", got)
	}
}
