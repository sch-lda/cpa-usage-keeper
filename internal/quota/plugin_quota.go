package quota

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"cpa-usage-keeper/internal/cpa/dto/response"
)

const (
	openCodeGoProviderID  = "opencode-go"
	commandCodeProviderID = "commandcode"
)

type windowPluginQuotaReader interface {
	FetchWindowPluginQuota(context.Context, string) (response.PluginQuota, int, error)
}

type windowPluginQuotaProvider struct {
	caller   ManagementClient
	provider string
}

type windowPluginQuotaRows []QuotaRow

func (p windowPluginQuotaProvider) Check(ctx context.Context, input ProviderInput) (ProviderOutput, error) {
	reader, ok := p.caller.(windowPluginQuotaReader)
	if !ok {
		return ProviderOutput{}, fmt.Errorf("CPA plugin quota reader is unavailable")
	}
	quota, statusCode, err := reader.FetchWindowPluginQuota(ctx, input.Identity.Identity)
	if err != nil {
		if statusCode >= http.StatusBadRequest {
			return ProviderOutput{}, ProviderHTTPError{StatusCode: statusCode}
		}
		return ProviderOutput{}, err
	}

	buckets := make(map[string]response.PluginQuotaBucket)
	for _, group := range quota.Groups {
		for _, bucket := range group.Buckets {
			if fraction := bucket.RemainingFraction; fraction != nil && *fraction >= 0 && *fraction <= 1 {
				buckets[bucket.Window] = bucket
			}
		}
	}
	keyPrefix := strings.ReplaceAll(p.provider, "-", "_")
	rows := make(windowPluginQuotaRows, 0, 3)
	for _, window := range []struct {
		name, label string
		period      QuotaWindow
	}{
		{"rolling", "5h", QuotaWindow{Seconds: intPtr(quotaWindowFiveHourSeconds)}},
		{"weekly", "Weekly", QuotaWindow{Seconds: intPtr(quotaWindowSevenDaySeconds)}},
		{"monthly", "Monthly", QuotaWindow{Duration: floatPtr(1), Unit: "month"}},
	} {
		bucket, ok := buckets[window.name]
		if !ok {
			continue
		}
		rows = append(rows, QuotaRow{
			Key:         keyPrefix + "." + window.name,
			Label:       window.label,
			Scope:       "window",
			UsedPercent: floatPtr((1 - *bucket.RemainingFraction) * 100),
			Window:      &window.period,
			ResetAt:     bucket.ResetTime,
		})
	}
	if len(rows) == 0 {
		return ProviderOutput{}, fmt.Errorf("%s quota returned no usable windows", p.provider)
	}
	return ProviderOutput{Provider: p.provider, Result: rows}, nil
}
