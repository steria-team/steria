package pictures

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const maxProblems = 5000
const problemRetention = 90 * 24 * time.Hour

// Problem groups repeated occurrences by house, algorithm revision, stage,
// category and outcome; its fields never contain provider payloads or prompts.
type Problem struct {
	City              string    `json:"city,omitempty"`
	HouseID           string    `json:"house_id"`
	Algorithm         string    `json:"algorithm"`
	Edition           string    `json:"edition"`
	Stage             string    `json:"stage"`
	Category          string    `json:"category"`
	Status            string    `json:"status"`
	FirstAt           time.Time `json:"first_at"`
	LastAt            time.Time `json:"last_at"`
	Count             int       `json:"count"`
	HTTPStatus        int       `json:"http_status,omitempty"`
	ProviderCode      string    `json:"provider_code,omitempty"`
	Operation         string    `json:"operation,omitempty"`
	ProviderParameter string    `json:"provider_parameter,omitempty"`
	PromptRunes       int       `json:"prompt_runes,omitempty"`
	PromptUTF8Bytes   int       `json:"prompt_utf8_bytes,omitempty"`
	PromptUTF16Units  int       `json:"prompt_utf16_units,omitempty"`
}

type ProblemFilter struct {
	Algorithm, Status string
	From              time.Time
	Offset, Limit     int
}

type ProblemPage struct {
	Problems   []Problem `json:"problems"`
	Total      int       `json:"total"`
	NextOffset *int      `json:"next_offset,omitempty"`
}

type diagnostic struct {
	stage, category                                string
	httpStatus                                     int
	providerCode, operation                        string
	providerParameter                              string
	promptRunes, promptUTF8Bytes, promptUTF16Units int
}

func diagnose(stage string, err error) diagnostic {
	d := diagnostic{stage: stage, category: category(err)}
	var status *statusError
	if errors.As(err, &status) {
		d.httpStatus, d.providerCode, d.operation, d.providerParameter = status.code, status.providerCode, status.operation, status.parameter
	}
	return d
}

func category(err error) string {
	if err == nil {
		return "unknown"
	}
	var searchXML *searchXMLFailure
	if errors.As(err, &searchXML) {
		return searchXML.category()
	}
	switch {
	case errors.Is(err, errWebSearchCooldown):
		return "rate_limited"
	case errors.Is(err, errProviderEmpty):
		return "provider_empty_answer"
	case errors.Is(err, errProviderTruncated):
		return "provider_truncated_answer"
	case errors.Is(err, errProviderUnexpectedFinish):
		return "provider_unexpected_finish"
	case errors.Is(err, errProviderInvalidSchema):
		return "invalid_schema"
	case errors.Is(err, errCanaryCallLimit):
		return "canary_call_limit"
	case errors.Is(err, errInvalidPrompt):
		return "invalid_prompt"
	case errors.Is(err, ErrRefused), errors.Is(err, errProviderFiltered):
		return "refused"
	}
	var fieldType *json.UnmarshalTypeError
	if errors.As(err, &fieldType) {
		return "invalid_schema"
	}
	if errors.Is(err, errInvalidAnswer) {
		return "invalid_response"
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return "network"
	}
	var encoding base64.CorruptInputError
	if errors.As(err, &encoding) {
		return "invalid_response"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	var status *statusError
	if errors.As(err, &status) && status.providerCode == "response_read_error" {
		return "network"
	}
	if errors.As(err, &status) && status.code != 0 {
		switch {
		case status.contentFiltered():
			return "refused"
		case status.code == 408 || status.code == 504 || status.providerCode == "deadline_exceeded":
			return "timeout"
		case status.code == 401 || status.code == 403:
			return "provider_auth"
		case status.code == 429 || status.providerCode == "resource_exhausted" || status.providerCode == "rate_limit_exceeded" || status.providerCode == "insufficient_quota":
			return "rate_limited"
		case status.providerCode == "invalid_prompt":
			return "invalid_prompt"
		case strings.HasPrefix(status.providerCode, "invalid_image") || status.providerCode == "image_too_large" || status.providerCode == "image_too_small" || status.providerCode == "image_parse_error" || status.providerCode == "image_file_too_large" || status.providerCode == "unsupported_image_media_type" || status.providerCode == "empty_image_file" || status.providerCode == "failed_to_download_image" || status.providerCode == "image_file_not_found":
			return "invalid_image_input"
		case status.code >= 500:
			return "provider_unavailable"
		default:
			return "provider_request"
		}
	}
	var syntax *json.SyntaxError
	if errors.As(err, &syntax) {
		return "invalid_response"
	}
	var path *fs.PathError
	if errors.As(err, &path) {
		return "storage"
	}
	var network net.Error
	if errors.As(err, &network) {
		if network.Timeout() {
			return "timeout"
		}
		return "network"
	}
	return "other"
}

// noteDiagnostic accepts only stages derived from our own call sites.
// Text from providers is deliberately not retained.
func noteDiagnostic(what string, err error) diagnostic {
	result := diagnose("", err)
	switch {
	case what == "поиск фото" || what == "бета: поиск фото":
		result.stage = "searching"
	case strings.HasPrefix(what, "загрузка фото") || what == "бета: загрузка фото":
		result.stage = "photo_loading"
		if result.category == "other" {
			result.category = "photos_unavailable"
		}
	case strings.HasPrefix(what, "изучение фото"):
		result.stage = "studying"
		if result.category == "other" {
			result.category = "invalid_or_unusable_response"
		}
	case what == "ревью по фото" || what == "ревью промпта" || what == "нейтральное описание":
		result.stage = "reviewing"
	case strings.HasPrefix(what, "художник отказался"):
		result.stage = "painting"
	default:
		result.stage = "unknown"
	}
	return result
}

func (service *Service) problemsPath() string {
	return filepath.Join(service.dir, "generation-problems.db")
}

func (service *Service) loadProblems() ([]Problem, error) {
	raw, err := os.ReadFile(service.problemsPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var data []Problem
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, err
	}
	for i := range data {
		data[i].City = problemCity(data[i].HouseID)
	}
	return data, nil
}

func trimProblems(data []Problem, now time.Time) []Problem {
	cutoff := now.Add(-problemRetention)
	data = slices.DeleteFunc(data, func(p Problem) bool { return p.LastAt.Before(cutoff) })
	slices.SortStableFunc(data, func(a, b Problem) int { return b.LastAt.Compare(a.LastAt) })
	return data[:min(len(data), maxProblems)]
}

// recordProblems runs under the service mutex. Only sanitized fields go to
// this independent atomically replaced journal, which Reset never deletes.
func (service *Service) recordProblems(id string, diagnostics []diagnostic, status string) error {
	now := service.now().UTC()
	data := trimProblems(slices.Clone(service.problems), now)
	algorithm, edition := "classic", Edition
	if strings.HasSuffix(id, betaSuffix) {
		algorithm, edition = "beta", BetaEdition
	}
	if strings.HasSuffix(id, approximateSuffix) {
		algorithm, edition = "approximate", ApproximateEdition
	}
	if strings.HasSuffix(id, geometryCanarySuffix) {
		algorithm, edition = "geometry_canary", GeometryCanaryEdition
	}
	houseID := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(id, betaSuffix), approximateSuffix), geometryCanarySuffix)
	for _, item := range diagnostics {
		pos := slices.IndexFunc(data, func(p Problem) bool {
			return p.HouseID == houseID && p.Algorithm == algorithm && p.Edition == edition && p.Stage == item.stage && p.Category == item.category && p.Status == status && p.HTTPStatus == item.httpStatus && p.ProviderCode == item.providerCode && p.Operation == item.operation && p.ProviderParameter == item.providerParameter
		})
		if pos >= 0 {
			data[pos].Count++
			data[pos].LastAt = now
			data[pos].PromptRunes, data[pos].PromptUTF8Bytes, data[pos].PromptUTF16Units = item.promptRunes, item.promptUTF8Bytes, item.promptUTF16Units
		} else {
			data = append(data, Problem{City: problemCity(houseID), HouseID: houseID, Algorithm: algorithm, Edition: edition, Stage: item.stage, Category: item.category, Status: status, HTTPStatus: item.httpStatus, ProviderCode: item.providerCode, Operation: item.operation, ProviderParameter: item.providerParameter, PromptRunes: item.promptRunes, PromptUTF8Bytes: item.promptUTF8Bytes, PromptUTF16Units: item.promptUTF16Units, FirstAt: now, LastAt: now, Count: 1})
		}
	}
	data = trimProblems(data, now)
	raw, err := json.Marshal(data)
	if err == nil {
		err = service.writeProblems(raw)
	}
	service.problems = data
	return err
}

func (service *Service) Problems(filter ProblemFilter) ProblemPage {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	data := trimProblems(slices.Clone(service.problems), service.now().UTC())
	matched := make([]Problem, 0)
	for _, item := range data {
		if filter.Algorithm != "" && filter.Algorithm != item.Algorithm || filter.Status != "" && filter.Status != item.Status || !filter.From.IsZero() && item.LastAt.Before(filter.From) {
			continue
		}
		matched = append(matched, item)
	}
	limit := filter.Limit
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	start := min(max(0, filter.Offset), len(matched))
	end := min(start+limit, len(matched))
	result := ProblemPage{Problems: matched[start:end], Total: len(matched)}
	if end < len(matched) {
		result.NextOffset = &end
	}
	return result
}

// writeProblems makes the new journal durable before atomically replacing the old snapshot.
func (service *Service) writeProblems(raw []byte) error {
	return writeDurable(service.problemsPath(), raw)
}

// writeDurable creates a private, fsynced snapshot and atomically replaces the file.
func writeDurable(path string, raw []byte) error {
	directory := filepath.Dir(path)
	tmp, err := os.CreateTemp(directory, ".snapshot-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	dir, err := os.Open(directory)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

func problemCity(id string) string {
	for _, city := range []string{"msk", "bangkok", "samui", "nyc"} {
		if strings.HasPrefix(id, city+"-") {
			return city
		}
	}
	return "spb"
}
