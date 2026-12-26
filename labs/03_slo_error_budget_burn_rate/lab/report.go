package main

import (
	"fmt"
	"time"

	"03_slo_error_budget_burn_rate/slo"
)

type PolicyScenarioResult struct {
	Name   string
	Result slo.Result
}

// PrintAlertComparison displays the alert evaluation comparison table across 5-minute rolling windows.
func PrintAlertComparison(results []AlertResult, latencyThreshold time.Duration, sloObjective float64, minEvents int) {
	fmt.Println("==========================================================================================================")
	fmt.Println("LAB 03: SYNTHETIC LATENCY ALERT COMPARISON (MEAN vs P99 vs THRESHOLD-RATIO)")
	fmt.Println("==========================================================================================================")
	fmt.Printf("Success criterion: latency <= %s | SLO: %.2f%% | Alert window: 5m | Min events: %d\n\n",
		latencyThreshold,
		sloObjective*100,
		minEvents,
	)
	fmt.Printf("%-13s %7s %8s %8s %8s %7s   %-18s   %-24s\n",
		"WINDOW", "EVENTS", "MEAN", "P99", "GOOD", "BURN", "RAW (P99 / RATIO)", "GATED (P99 / RATIO)")
	fmt.Println("----------------------------------------------------------------------------------------------------------")

	for _, res := range results {
		windowStr := fmt.Sprintf("%s-%s", res.Start.Format("15:04"), res.Start.Add(5*time.Minute).Format("15:04"))
		if !res.HasData {
			fmt.Printf("%-13s %7d %8s %8s %8s %7s   %-18s   %-24s\n",
				windowStr, 0, "no data", "no data", "no data", "no data", "no data", "no data")
			continue
		}

		rawAlerts := fmt.Sprintf("%-5s / %-5s", formatAlertState(res.P99AlertRaw), formatAlertState(res.RatioAlertRaw))
		gatedAlerts := formatGatedAlerts(res)

		fmt.Printf("%-13s %7d %8s %8s %7.2f%% %6.2fx   %-18s   %-24s\n",
			windowStr,
			res.Total,
			res.Mean.Round(time.Millisecond),
			res.P99.Round(time.Millisecond),
			res.GoodRatio*100,
			res.BurnRate,
			rawAlerts,
			gatedAlerts,
		)
	}

	fmt.Println("----------------------------------------------------------------------------------------------------------")
	fmt.Println("Alert Strategy & Suppression Tradeoffs:")
	fmt.Println("1. MEAN Latency: Ineffective for SLO tracking (always 'ok'); completely masks tail degradation (4% slow at 10:40).")
	fmt.Println("2. Raw Sensitivity: Both p99 and Threshold-Ratio alert on 1 slow event out of 50 (10:15-10:20), because 98% < 99% SLO.")
	fmt.Println("   Labeling this as a p99-only 'false alarm' is inaccurate: both metrics mathematically reflect real budget depletion.")
	fmt.Println("3. Symmetric Traffic Gating: Applying minEvents (>=100) suppresses both p99 and Ratio alerts during low volume.")
	fmt.Println("4. Volume Suppression Tradeoff: Gating prevents alert fatigue from small-sample statistical anomalies,")
	fmt.Println("   but introduces a critical detection blind spot by masking genuine service degradation during low-traffic periods.")
	fmt.Println("==========================================================================================================")
}

// PrintPolicyComparison outputs calculated SLO metrics under distinct telemetry quality policies.
func PrintPolicyComparison(scenarios []PolicyScenarioResult) {
	fmt.Println("\n==========================================================================================================")
	fmt.Println("TELEMETRY QUALITY IMPACT ON SLO CALCULATION (MISSING & LATE DATA POLICIES)")
	fmt.Println("Injected faults: missing bucket at 10:17; delayed bucket with error burst at 10:42 (3 min delay)")
	fmt.Println("==========================================================================================================")
	fmt.Printf("%-32s %13s %10s %10s %13s %10s %10s\n",
		"POLICY", "GOOD/VALID", "SLI", "BURN", "BUDGET LEFT", "TTE", "COVERAGE")
	fmt.Println("----------------------------------------------------------------------------------------------------------")

	for _, sc := range scenarios {
		res := sc.Result
		fmt.Printf("%-32s %6d/%-6d %9.3f%% %9.3fx %12.2f%% %10s %9.2f%%\n",
			sc.Name,
			res.Good,
			res.Total,
			res.GoodRatio*100,
			res.BurnRate,
			res.ErrorBudgetRemainingFraction*100,
			formatTTE(res),
			res.Coverage*100,
		)
	}

	fmt.Println("----------------------------------------------------------------------------------------------------------")
	fmt.Println("Data Quality Policy Takeaways:")
	fmt.Println("1. 'drop late': Discarding late samples masks real outages (remaining budget looks healthier: 23.4% instead of 17.6%).")
	fmt.Println("2. 'missing as bad': Pessimistically penalizing absent intervals rapidly depletes error budget (only 8.6% left).")
	fmt.Println("==========================================================================================================")
}

func formatAlertState(alert bool) string {
	if alert {
		return "ALERT"
	}
	return "ok"
}

func formatGatedAlerts(res AlertResult) string {
	if !res.SufficientTraffic {
		return "suppressed (low traffic)"
	}
	return fmt.Sprintf("%-5s / %-5s", formatAlertState(res.P99Alert), formatAlertState(res.RatioAlert))
}

func formatTTE(res slo.Result) string {
	if !res.TimeToExhaustionKnown {
		return "infinite"
	}
	return res.TimeToExhaustion.Round(time.Second).String()
}
