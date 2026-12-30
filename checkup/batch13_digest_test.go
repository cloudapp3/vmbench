package checkup

import (
	"testing"

	"github.com/cloudapp3/vmbench/bench/netio"
	"github.com/cloudapp3/vmbench/i18n"
)

func TestDigestRoutesPrefersConfirmedBackboneOverTrailingMixedAndInconclusive(t *testing.T) {
	results := []RouteRun{
		{
			Target:         netio.TraceTarget{Name: "GZ CT 163", Carrier: "CT"},
			Classification: &netio.RouteClassification{Code: "ct_destination_only", Label: "仅见电信目的网", Confidence: "inconclusive", Rank: 0},
		},
		{
			Target:         netio.TraceTarget{Name: "GZ CT CN2", Carrier: "CT"},
			Classification: &netio.RouteClassification{Code: "ct_cn2_mixed", Label: "电信CN2混合 [优化线路]", Confidence: "mixed", Rank: 3, Evidence: "AS4809 appears only as trailing destination-network hops; CN2 carriage unconfirmed"},
		},
		{
			Target:         netio.TraceTarget{Name: "GZ CU 169", Carrier: "CU"},
			Classification: &netio.RouteClassification{Code: "cu_unknown", Label: "未见联通骨干", Confidence: "inconclusive", Rank: 0},
		},
		{
			Target:         netio.TraceTarget{Name: "GZ CU A", Carrier: "CU"},
			Classification: &netio.RouteClassification{Code: "cu_9929_mixed", Label: "联通9929混合 [优化线路]", Confidence: "mixed", Rank: 3, Evidence: "AS9929 appears only as trailing destination-network hops; 9929 carriage unconfirmed"},
		},
		{
			Target:         netio.TraceTarget{Name: "CD CT 163", Carrier: "CT"},
			Classification: &netio.RouteClassification{Code: "ct_163", Label: "电信163   [普通直连]", Confidence: "confirmed", Rank: 2},
		},
		{
			Target:         netio.TraceTarget{Name: "CD CU 169", Carrier: "CU"},
			Classification: &netio.RouteClassification{Code: "cu_4837", Label: "联通4837  [普通直连]", Confidence: "confirmed", Rank: 2},
		},
		{
			Target:         netio.TraceTarget{Name: "CD CM CMNET", Carrier: "CM"},
			Classification: &netio.RouteClassification{Code: "cm_cmi", Label: "移动CMI   [普通直连]", Confidence: "confirmed", Rank: 2},
		},
	}

	if got := DigestRoutesCanonical(results); got != "CT:163 / CU:4837 / CM:CMI" {
		t.Fatalf("DigestRoutesCanonical() = %q, want %q", got, "CT:163 / CU:4837 / CM:CMI")
	}

	prev := i18n.Lang()
	i18n.SetLang("zh-CN")
	defer i18n.SetLang(prev)
	if gotZH := digestRoutes(results); gotZH != "电信:163/联通:4837/移动:CMI" {
		t.Fatalf("digestRoutes(zh-CN) = %q, want %q", gotZH, "电信:163/联通:4837/移动:CMI")
	}
}

func TestDigestRoutesPrefersConfirmedPremiumOverConfirmedOrdinary(t *testing.T) {
	results := []RouteRun{
		{
			Target:         netio.TraceTarget{Name: "CD CT 163", Carrier: "CT"},
			Classification: &netio.RouteClassification{Code: "ct_163", Label: "电信163   [普通直连]", Confidence: "confirmed", Rank: 2},
		},
		{
			Target:         netio.TraceTarget{Name: "GZ CT 163", Carrier: "CT"},
			Classification: &netio.RouteClassification{Code: "ct_cn2_gia", Label: "电信CN2GIA [精品线路]", Confidence: "confirmed", Rank: 5},
		},
		{
			Target:         netio.TraceTarget{Name: "GZ CU 169", Carrier: "CU"},
			Classification: &netio.RouteClassification{Code: "cu_9929", Label: "联通9929   [精品线路]", Confidence: "confirmed", Rank: 5},
		},
		{
			Target:         netio.TraceTarget{Name: "GZ CM CMNET", Carrier: "CM"},
			Classification: &netio.RouteClassification{Code: "cm_cmin2", Label: "移动CMIN2  [精品线路]", Confidence: "confirmed", Rank: 5},
		},
	}
	if got := DigestRoutesCanonical(results); got != "CT:CN2GIA / CU:9929 / CM:CMIN2" {
		t.Fatalf("DigestRoutesCanonical(premium) = %q, want %q", got, "CT:CN2GIA / CU:9929 / CM:CMIN2")
	}
}

func TestDigestRoutesMajorityVoteSeparatesDetourAndCrossCarrierBorrow(t *testing.T) {
	results := []RouteRun{
		{
			Target:         netio.TraceTarget{Name: "GZ CT 163", Carrier: "CT"},
			Classification: &netio.RouteClassification{Code: "ct_163", Label: "电信163   [普通直连]", Confidence: "confirmed", Rank: 2},
		},
		{
			Target:         netio.TraceTarget{Name: "BJ CT 163", Carrier: "CT"},
			Classification: &netio.RouteClassification{Code: "ct_163_detour", Label: "电信163   [绕路线路]", Confidence: "confirmed", Rank: 1, Detour: true},
		},
		{
			Target:         netio.TraceTarget{Name: "SH CT 163", Carrier: "CT"},
			Classification: &netio.RouteClassification{Code: "ct_163_detour", Label: "电信163   [绕路线路]", Confidence: "confirmed", Rank: 1, Detour: true},
		},
		{
			Target:         netio.TraceTarget{Name: "CD CT 163", Carrier: "CT"},
			Classification: &netio.RouteClassification{Code: "ct_163_detour", Label: "电信163   [绕路线路]", Confidence: "confirmed", Rank: 1, Detour: true},
		},
		{
			Target:         netio.TraceTarget{Name: "BJ CU 169", Carrier: "CU"},
			Classification: &netio.RouteClassification{Code: "cu_via_cmin2", Label: "联通借道CMIN2 [优化线路]", Confidence: "confirmed", Rank: 4},
		},
		{
			Target:         netio.TraceTarget{Name: "BJ CM CMNET", Carrier: "CM"},
			Classification: &netio.RouteClassification{Code: "cm_cmi_sb", Label: "移动CMI·软银 [优化线路]", Confidence: "confirmed", Rank: 3},
		},
	}
	if got := DigestRoutesCanonical(results); got != "CT:163(绕路) / CU:借道CMIN2 / CM:CMI·软银" {
		t.Fatalf("DigestRoutesCanonical(detour+borrow+sb) = %q, want %q", got, "CT:163(绕路) / CU:借道CMIN2 / CM:CMI·软银")
	}
}
