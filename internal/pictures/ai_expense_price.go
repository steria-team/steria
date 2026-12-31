package pictures

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// Published Yandex RUB tariffs, VAT included, checked 2026-12-31:
// https://aistudio.yandex.ru/ru/docs/ai-studio/pricing
// https://aistudio.yandex.ru/ru/docs/search-api/pricing
// Token counters are usage, not an invoice. Store rounded milli-RUB estimates
// (ceil once per HTTP request); never infer actual debits, discounts or credits.
func expenseInt(n int64) *int64 { return &n }

func (y *Yandex) aiSpec(operation string, body any) aiExpenseSpec {
	switch operation {
	case "paint":
		if params, ok := body.(map[string]any); ok && params["model"] == "art://"+y.Folder+"/"+yandexImageModel {
			return aiExpenseSpec{operation: "drawing_image", reserved: expenseInt(2230)}
		}
		return aiExpenseSpec{}
	case "photo_search":
		return aiExpenseSpec{operation: "photo_search", reserved: expenseInt(915)}
	case "research":
		if params, ok := body.(map[string]any); ok && params["model"] == "gpt://"+y.Folder+"/"+yandexTextModel {
			return aiExpenseSpec{operation: "web_research"}
		}
		return aiExpenseSpec{}
	case "chat":
		params, ok := body.(map[string]any)
		if !ok {
			return aiExpenseSpec{}
		}
		switch params["model"] {
		case "gpt://" + y.Folder + "/" + yandexEyeModel:
			return aiExpenseSpec{operation: "vision_study"}
		case "gpt://" + y.Folder + "/" + yandexTextModel:
			return aiExpenseSpec{operation: "text_review"}
		case "gpt://" + y.Folder + "/aliceai-llm-flash":
			spec := aiExpenseSpec{operation: "flash_extract"}
			// The admitted short extraction can be conservatively reserved
			// for at most 10000 input and 1500 output tokens. For unbounded
			// input/output, do not invent a maximum.
			if messages, ok := params["messages"].([]map[string]any); ok && len(messages) == 1 && params["max_completion_tokens"] == 1500 {
				if prompt, ok := messages[0]["content"].(string); ok && len(prompt) <= 8000 {
					spec.reserved = expenseInt(1300)
				}
			}
			return spec
		}
	}
	return aiExpenseSpec{}
}

type expenseTokenDetails struct {
	Cached *int64 `json:"cached_tokens"`
	Tools  *int64 `json:"tool_tokens"`
}

type expenseResponseUsage struct {
	Prompt       *int64              `json:"prompt_tokens"`
	Completion   *int64              `json:"completion_tokens"`
	Input        *int64              `json:"input_tokens"`
	Output       *int64              `json:"output_tokens"`
	Total        *int64              `json:"total_tokens"`
	PromptDetail expenseTokenDetails `json:"prompt_tokens_details"`
	InputDetail  expenseTokenDetails `json:"input_tokens_details"`
}

type expenseRates struct {
	input, output, cached, tool int64 // micro-RUB per token, RUB with VAT
}

func expenseTokenRates(op string) (expenseRates, bool) {
	switch op {
	case "vision_study":
		return expenseRates{200, 300, 50, 50}, true
	case "flash_extract":
		return expenseRates{100, 200, 25, 25}, true
	case "text_review", "web_research":
		return expenseRates{500, 1200, 500, 130}, true
	}
	return expenseRates{}, false
}

func expenseTokenCounter(v *int64) bool {
	return v != nil && *v >= 0 && *v <= 10000000
}

func expenseTokens(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}

func expenseNight(t time.Time) bool {
	h := t.In(time.FixedZone("MSK", 3*60*60)).Hour()
	return h < 8
}

func settleAIExpense(c AIExpenseCall, finished time.Time, status int, answer []byte, incomplete bool) AIExpenseCall {
	c.FinishedAt = &finished
	c.PriceStatus, c.Outcome, c.Result = "unknown", "unknown", "network_unknown"
	if status >= 100 && status <= 599 {
		c.HTTPStatus = status
	}
	if status == 0 {
		return c
	}
	if incomplete {
		c.Result = "body_incomplete"
		return c
	}
	if status != http.StatusOK {
		c.Outcome, c.Result = "rejected", "provider_rejected"
		// Even documented nonbillable classes are not verified invoice
		// amounts. Retain an uncertain exposure if a fixed bound exists.
		return c
	}
	c.Outcome, c.Result = "observed", "response_received"
	if !json.Valid(answer) {
		c.Result = "invalid_response"
	}
	switch c.Operation {
	case "drawing_image", "photo_search":
		c.EstimatedMilliRub = c.ReservedMilliRub
		c.PriceStatus = "estimated"
		return c
	case mskSmartOperation:
		// Published smart snippet price per RU request. The separate reservation
		// is 2 RUB, conservatively including a possible additive plain charge.
		c.EstimatedMilliRub, c.PriceStatus = expenseInt(1500), "estimated"
		return c
	case "web_search":
		charge := int64(488)
		// Bound by the day rate. Use the discounted estimate only if both
		// sides of the dispatch are within the same Moscow night window.
		if expenseNight(c.StartedAt) && expenseNight(finished) && finished.Sub(c.StartedAt) < 8*time.Hour {
			charge = 366
		}
		c.EstimatedMilliRub, c.PriceStatus = &charge, "estimated"
		return c
	}
	rates, ok := expenseTokenRates(c.Operation)
	if !ok || c.Result == "invalid_response" {
		return c
	}
	var parsed struct {
		Usage   *expenseResponseUsage `json:"usage"`
		Status  string                `json:"status"`
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content string `json:"content"`
				Refusal string `json:"refusal"`
			} `json:"message"`
		} `json:"choices"`
		Output []struct {
			Type string `json:"type"`
			ID   string `json:"id"`
		} `json:"output"`
	}
	if json.Unmarshal(answer, &parsed) != nil {
		c.Result = "invalid_response"
		return c
	}
	if c.Operation == "web_research" {
		if parsed.Status != "completed" {
			c.Result = "provider_incomplete"
		}
		// Observable web-tool calls are part of this one physical request.
		// Do not create extra billable rows or retain their provider IDs.
		var count int64
		seen := map[string]bool{}
		for _, item := range parsed.Output {
			if item.Type == "web_search_call" && item.ID != "" && !seen[item.ID] {
				count++
				seen[item.ID] = true
			}
		}
		c.ObservedWebToolCalls = &count
	} else if len(parsed.Choices) == 0 || strings.TrimSpace(parsed.Choices[0].Message.Content) == "" {
		c.Result = "empty_answer"
	}
	if len(parsed.Choices) > 0 {
		choice := parsed.Choices[0]
		if choice.FinishReason == "content_filter" || strings.TrimSpace(choice.Message.Refusal) != "" {
			c.Result = "provider_filtered"
		} else if choice.FinishReason != "" && choice.FinishReason != "stop" {
			c.Result = "provider_incomplete"
		}
	}
	if parsed.Usage == nil {
		return c
	}
	usage := parsed.Usage
	in, out, details := usage.Prompt, usage.Completion, usage.PromptDetail
	if c.Operation == "web_research" {
		in, out, details = usage.Input, usage.Output, usage.InputDetail
	}
	if !expenseTokenCounter(in) || !expenseTokenCounter(out) || usage.Total != nil && (!expenseTokenCounter(usage.Total) || *usage.Total != *in+*out) {
		return c
	}
	if details.Cached != nil && !expenseTokenCounter(details.Cached) || details.Tools != nil && !expenseTokenCounter(details.Tools) {
		return c
	}
	cached, tools := expenseTokens(details.Cached), expenseTokens(details.Tools)
	if cached+tools > *in {
		return c
	}
	c.InputTokens, c.OutputTokens, c.CachedTokens, c.ToolTokens = in, out, details.Cached, details.Tools
	// Token subtype counters are a breakdown of total inputs. Without
	// a cached count use the uncached list tariff (conservative estimate).
	micro := (*in-cached-tools)*rates.input + cached*rates.cached + tools*rates.tool + *out*rates.output
	if c.Operation == "web_research" {
		micro += expenseTokens(c.ObservedWebToolCalls) * 915000
		// Legacy hosted web tool execution may perform internal searches
		// that the output does not expose. This remains a partial estimate,
		// not a known total; do not assume absent counters mean zero spend.
		c.PriceStatus = "partial"
	} else {
		c.PriceStatus = "estimated"
	}
	estimate := (micro + 999) / 1000
	c.EstimatedMilliRub = &estimate
	return c
}
