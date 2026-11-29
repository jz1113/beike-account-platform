package domain

import "testing"

func TestTokenLossGuardChecksEachBillingDimension(t *testing.T) {
	for _, tc := range []struct {
		name              string
		costIn, costOut   int64
		priceIn, priceOut int64
		wantLoss          bool
	}{
		{"output loss hidden by input", 2, 10, 100, 50, true},
		{"input loss hidden by output", 10, 2, 50, 1000, true},
		{"output break even", 2, 10, 100, 100, true},
		{"unpriced output", 2, 10, 100, 0, true},
		{"profitable dimensions", 2, 10, 100, 200, false},
		{"free dimensions", 0, 0, 0, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			price := ModelPrice{Billing: "token", OfficialCostCurrency: "CNY", OfficialCostMicros: tc.costIn * MicrosPerYuan,
				OfficialCostOutMicros: tc.costOut * MicrosPerYuan, PriceInMicros: tc.priceIn * MicrosPerPoint, PriceOutMicros: tc.priceOut * MicrosPerPoint}
			margin := EvaluateChannelMarginWithOut("channel", "channel", ChannelFX{BillingCurrency: "CNY"}, "", 0, 0, price, PricingSetting{PointsPerYuan: 10})
			if margin.IsLoss != tc.wantLoss {
				t.Fatalf("loss=%v, want %v (blended margin %v%%)", margin.IsLoss, tc.wantLoss, margin.MarginPercent)
			}
		})
	}
}

func TestTokenCostFallbackKeepsItsCurrency(t *testing.T) {
	price := ModelPrice{Billing: "token", OfficialCostCurrency: "USD", OfficialCostMicros: 5_000_000, OfficialCostOutMicros: 20_000_000,
		PriceInMicros: 1000 * MicrosPerPoint, PriceOutMicros: 2000 * MicrosPerPoint}
	for _, tc := range []struct {
		name            string
		currency        string
		in, out         int64
		factor          float64
		wantIn, wantOut int64
	}{
		{"output CNY only", "CNY", 0, 10_000_000, 1, 36_250_000, 10_000_000},
		{"output CNY discounted", "CNY", 0, 10_000_000, 0.5, 18_125_000, 5_000_000},
		{"output USD only", "USD", 0, 10_000_000, 1, 36_250_000, 72_500_000},
		{"legacy shared input override", "CNY", 2_000_000, 0, 1, 2_000_000, 2_000_000},
		{"both overrides", "CNY", 2_000_000, 10_000_000, 1, 2_000_000, 10_000_000},
		{"official defaults", "", 0, 0, 1, 36_250_000, 145_000_000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := ChannelFX{BillingCurrency: "CNY", CostFactor: tc.factor}
			for _, usage := range []struct{ input, output, want int64 }{{1_000_000, 0, tc.wantIn}, {0, 1_000_000, tc.wantOut}, {1_000_000, 1_000_000, tc.wantIn + tc.wantOut}} {
				got, _, _, _ := ComputeActualCostCNYMicrosWithOut(0, "", fx, 7.25, tc.currency, tc.in, tc.out, price, 0, usage.input, usage.output)
				if got != usage.want {
					t.Fatalf("input=%d output=%d: got %d, want %d", usage.input, usage.output, got, usage.want)
				}
			}
			margin := EvaluateChannelMarginWithOut("channel", "channel", fx, tc.currency, tc.in, tc.out, price, PricingSetting{USDToCNYRate: 7.25})
			if int64(margin.CostInCNYYuan*1e6) != tc.wantIn || int64(margin.CostOutCNYYuan*1e6) != tc.wantOut {
				t.Fatalf("margin and settlement disagree: input=%v output=%v", margin.CostInCNYYuan, margin.CostOutCNYYuan)
			}
		})
	}
}
