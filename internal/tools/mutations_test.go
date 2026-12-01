package tools

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/zelentsov-dev/apple-ads-mcp/internal/appleads"
	"github.com/zelentsov-dev/apple-ads-mcp/internal/optimization"
)

func TestFailedPreviewOmitsInvalidEmptyPreview(t *testing.T) {
	_, output, err := failedPreview(errors.New("invalid keyword"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(output)
	if err != nil {
		t.Fatal(err)
	}
	if output.Preview != nil || !json.Valid(data) {
		t.Fatalf("output=%+v json=%s", output, data)
	}
}

func TestTypedCampaignAndCreativeValidation(t *testing.T) {
	campaign := map[string]any{
		"name": "Fixture", "billingEvent": "TAPS", "promotedObjectType": "APPSTORE_APP", "promotedObjectId": "1234567890", "status": "PAUSED",
		"dailyBudget": map[string]any{"value": map[string]any{"amount": "10.00", "currency": "USD"}},
		"bidStrategy": map[string]any{"bidStrategyType": "MANUAL_CPT", "bidStrategyGoal": "TAP"},
		"targeting": map[string]any{
			"supplySource":    map[string]any{"include": []any{"APPSTORE"}},
			"supplyPlacement": map[string]any{"include": []any{"APPSTORE_SEARCH_RESULTS"}},
			"countryOrRegion": map[string]any{"include": []any{"US"}},
		},
	}
	if err := validateCampaignPayload(campaign, true); err != nil {
		t.Fatal(err)
	}
	campaign["bidStrategy"] = map[string]any{"bidStrategyType": "MANUAL_CPT", "bidStrategyGoal": "TAP", "bid": map[string]any{"amount": "1.00", "currency": "USD"}}
	if err := validateCampaignPayload(campaign, true); err == nil {
		t.Fatal("expected MANUAL_CPT campaign bid rejection")
	}
	campaign["bidStrategy"] = map[string]any{"bidStrategyType": "MAX_CONVERSIONS", "bidStrategyGoal": "INSTALL", "bid": map[string]any{"amount": "4.00", "currency": "USD"}}
	if err := validateCampaignPayload(campaign, true); err != nil {
		t.Fatal(err)
	}
	campaign["targeting"].(map[string]any)["supplyPlacement"] = map[string]any{"include": []any{"MAPS_SEARCH_RESULTS"}}
	if err := validateCampaignPayload(campaign, true); err == nil {
		t.Fatal("expected Maps placement rejection")
	}

	creative, err := typedPayloadMap(CreativeCreatePayload{
		Name: "Default Product Page", CreativeType: "DEFAULT_PRODUCT_PAGE",
		Destination: Destination{DestinationType: "APP_STORE_PRODUCT_PAGE", Parameters: &DestinationParameters{AdamID: "1234567890"}},
	})
	if err != nil || validateCreativePayload(creative, true) != nil {
		t.Fatalf("creative=%#v err=%v", creative, err)
	}
	creative["destination"].(map[string]any)["parameters"].(map[string]any)["productPageId"] = "unexpected"
	if err := validateCreativePayload(creative, true); err == nil {
		t.Fatal("expected DPP productPageId rejection")
	}
}

func TestTypedPayloadRejectsAppleInvalidNameSeparator(t *testing.T) {
	payload := map[string]any{
		"name": "Validation | Search Results", "billingEvent": "TAPS", "promotedObjectType": "APPSTORE_APP", "promotedObjectId": "1234567890",
		"dailyBudget": map[string]any{"value": map[string]any{"amount": "10.00", "currency": "USD"}},
		"targeting": map[string]any{
			"supplyPlacement": map[string]any{"include": []any{"APPSTORE_SEARCH_RESULTS"}},
			"countryOrRegion": map[string]any{"include": []any{"US"}},
		},
	}
	if err := validateTypedResourcePayload("campaigns", true, payload); err == nil || !strings.Contains(err.Error(), "vertical-bar") {
		t.Fatalf("err=%v", err)
	}
}

func TestExplicitAdsPlacementMatrix(t *testing.T) {
	cases := []struct {
		placement    string
		creativeType string
		want         bool
	}{
		{placement: "APPSTORE_SEARCH_RESULTS", creativeType: "CUSTOM_PRODUCT_PAGE", want: true},
		{placement: "APPSTORE_SEARCH_RESULTS", creativeType: "DEFAULT_PRODUCT_PAGE", want: false},
		{placement: "APPSTORE_SEARCH_RESULTS", creativeType: "", want: false},
	}
	for _, placement := range []string{"APPSTORE_SEARCH_TAB", "APPSTORE_TODAY_TAB", "APPSTORE_PRODUCT_PAGES"} {
		for _, creativeType := range []string{"DEFAULT_PRODUCT_PAGE", "CUSTOM_PRODUCT_PAGE"} {
			cases = append(cases, struct {
				placement    string
				creativeType string
				want         bool
			}{placement: placement, creativeType: creativeType, want: true})
		}
	}
	for _, tc := range cases {
		if got := explicitAdsSupported(tc.placement, tc.creativeType); got != tc.want {
			t.Fatalf("explicitAdsSupported(%q, %q) = %v, want %v", tc.placement, tc.creativeType, got, tc.want)
		}
	}
}

func TestBulkScopeQueryBindsWholeInventory(t *testing.T) {
	request := scopeQuery("adGroupId", "123")
	filters, ok := request["filters"].([]any)
	if !ok || len(filters) != 1 {
		t.Fatalf("filters=%#v", request["filters"])
	}
	filter, ok := filters[0].(map[string]any)
	if !ok || filter["field"] != "adGroupId" || fmt.Sprint(filter["value"]) != "123" {
		t.Fatalf("filter=%#v", filters[0])
	}
	pagination := request["pagination"].(map[string]any)
	if pagination["fetchTotalCount"] != true {
		t.Fatalf("pagination=%#v", pagination)
	}
	campaignRequest := scopeQuery("campaignId", "456")
	campaignFilters := campaignRequest["filters"].([]any)
	if len(campaignFilters) != 2 || campaignFilters[1].(map[string]any)["operator"] != "IS_NULL" {
		t.Fatalf("campaign filters=%#v", campaignFilters)
	}
}

func TestAdGroupCreateRequiresStartTime(t *testing.T) {
	payload, err := typedPayloadMap(AdGroupCreatePayload{Name: "Fixture", CampaignID: "123", PricingModel: "CPT", Status: "PAUSED"})
	if err != nil {
		t.Fatal(err)
	}
	if err := validateTypedResourcePayload("adgroups", true, payload); err == nil || !strings.Contains(err.Error(), "startTime") {
		t.Fatalf("err=%v", err)
	}
}

func TestBulkAndRecommendationSafetyValidation(t *testing.T) {
	seen := map[string]struct{}{}
	if _, _, err := validateCorrelationID("0", seen); err != nil {
		t.Fatal(err)
	}
	if _, _, err := validateCorrelationID(0, seen); err == nil {
		t.Fatal("expected duplicate correlationId rejection")
	}
	if _, _, err := validateCorrelationID("opaque", map[string]struct{}{}); err == nil {
		t.Fatal("expected non-numeric correlationId rejection")
	}
	seen = map[string]struct{}{}
	if normalized, _, err := validateCorrelationID("001", seen); err != nil || normalized != "1" {
		t.Fatalf("normalized=%q err=%v", normalized, err)
	}
	if _, _, err := validateCorrelationID(1, seen); err == nil {
		t.Fatal("expected duplicate rejection after correlationId normalization")
	}
	if err := validateBulkCount(101); err == nil {
		t.Fatal("expected bulk count rejection")
	}
	left := appleads.Money{Amount: "10.01", Currency: "USD"}
	right := appleads.Money{Amount: "10.00", Currency: "USD"}
	if compared, err := compareMoney(left, right); err != nil || compared <= 0 {
		t.Fatalf("compared=%d err=%v", compared, err)
	}
	if _, err := compareMoney(left, appleads.Money{Amount: "10.00", Currency: "EUR"}); err == nil {
		t.Fatal("expected currency mismatch rejection")
	}
}

func TestCreateVerificationQueryUsesExplicitParent(t *testing.T) {
	request := createVerificationQuery("keywords", map[string]any{"adGroupId": "123"})
	filters, ok := request["filters"].([]any)
	if !ok || len(filters) != 1 {
		t.Fatalf("request=%#v", request)
	}
	filter, ok := filters[0].(map[string]any)
	if !ok || filter["field"] != "adGroupId" || fmt.Sprint(filter["value"]) != "123" {
		t.Fatalf("filter=%#v", filters[0])
	}
}

func TestAdGroupSpecializedMoneyPayloadsAreJSONObjects(t *testing.T) {
	money := appleads.Money{Amount: "0.25", Currency: "USD"}
	for name, build := range map[string]func(appleads.Money) (map[string]any, error){
		"bid":     adGroupBidUpdatePayload,
		"cpa cap": adGroupCPACapUpdatePayload,
	} {
		payload, err := build(money)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if err := validateTypedResourcePayload("adgroups", false, payload); err != nil {
			t.Fatalf("%s payload: %v", name, err)
		}
	}
}

func TestAppStoreBidStrategyValidation(t *testing.T) {
	for _, strategy := range []map[string]any{
		{"bidStrategyType": "MANUAL_CPM"},
		{"bidStrategyType": "MAX_ENGAGEMENTS"},
		{"bidStrategyType": "MAX_CONVERSIONS", "bid": map[string]any{"amount": "1.00", "currency": "USD"}},
	} {
		if err := validateBidStrategy(strategy); err == nil {
			t.Fatalf("expected strategy rejection: %#v", strategy)
		}
	}
	if err := validateBidStrategyForOperation("campaigns", map[string]any{"bidStrategyType": "MANUAL_CPT", "bidStrategyGoal": "TAP"}, true, true); err != nil {
		t.Fatal(err)
	}
	if err := validateBidStrategyForOperation("campaigns", map[string]any{"bidStrategyType": "MANUAL_CPT", "bidStrategyGoal": "TAP", "bid": map[string]any{"amount": "1.00", "currency": "USD"}}, true, true); err == nil {
		t.Fatal("expected campaign MANUAL_CPT bid rejection")
	}
	if err := validateBidStrategyForOperation("campaigns", map[string]any{"bidStrategyType": "MAX_CONVERSIONS", "bidStrategyGoal": "INSTALL", "bid": map[string]any{"amount": "1.00", "currency": "USD"}}, true, true); err != nil {
		t.Fatal(err)
	}
	if err := validateBidStrategyForOperation("campaigns", map[string]any{"bidStrategyType": "MAX_CONVERSIONS", "bidStrategyGoal": "INSTALL"}, true, true); err == nil {
		t.Fatal("expected campaign MAX_CONVERSIONS missing bid rejection")
	}
	if err := validateBidStrategy(map[string]any{"bidStrategyType": "MANUAL_CPT", "bidStrategyGoal": "TAP", "bid": map[string]any{"amount": "1.00", "currency": "USD"}}); err != nil {
		t.Fatal(err)
	}
	if err := validateBidStrategy(map[string]any{"bidStrategyType": "MAX_CONVERSIONS", "bidStrategyGoal": "INSTALL"}); err != nil {
		t.Fatal(err)
	}
}

func TestOptimizationMutationMapping(t *testing.T) {
	resource, payload, err := optimizationMutation(optimization.PlanAction{ResourceType: "campaign", Action: "budget_increase", After: map[string]any{"dailyBudget": appleads.Money{Amount: "11.00", Currency: "USD"}}})
	dailyBudget := payload["dailyBudget"].(map[string]any)["value"].(appleads.Money)
	if err != nil || resource != "campaigns" || dailyBudget.Amount != "11.00" {
		t.Fatalf("resource=%q payload=%#v err=%v", resource, payload, err)
	}
	if _, _, err := optimizationMutation(optimization.PlanAction{ResourceType: "campaign", Action: "delete"}); err == nil {
		t.Fatal("delete must never be generated by optimization")
	}
}

func TestDeleteRequiresServerAndSessionGates(t *testing.T) {
	service := &Service{}
	if err := service.deleteAllowed(t.Context(), "owner", "123"); err == nil || !strings.Contains(err.Error(), "--allow-deletes") {
		t.Fatalf("err=%v", err)
	}
	service.allowDeletes = true
	t.Setenv("APPLE_ADS_ALLOW_DELETES", "false")
	if err := service.deleteAllowed(t.Context(), "owner", "123"); err == nil || !strings.Contains(err.Error(), "APPLE_ADS_ALLOW_DELETES") {
		t.Fatalf("err=%v", err)
	}
}

func TestSharedBudgetAccountAndAssignmentSafety(t *testing.T) {
	budget := map[string]any{"adAccountIds": []any{"123"}}
	if err := validateSharedBudgetAccount(budget, "123"); err != nil {
		t.Fatal(err)
	}
	for _, value := range []any{
		map[string]any{},
		map[string]any{"adAccountIds": []any{"123", "456"}},
		map[string]any{"adAccountIds": []any{"456"}},
	} {
		if err := validateSharedBudgetAccount(value, "123"); err == nil {
			t.Fatalf("expected account binding rejection for %#v", value)
		}
	}
	campaign := map[string]any{"sharedBudgets": []any{map[string]any{"budgetId": "10"}, map[string]any{"budgetId": "20"}}}
	assigned, err := nextSharedBudgetAssignments(campaign, "30", true)
	if err != nil || strings.Join(assigned, ",") != "10,20,30" {
		t.Fatalf("assigned=%v err=%v", assigned, err)
	}
	unassigned, err := nextSharedBudgetAssignments(campaign, "10", false)
	if err != nil || strings.Join(unassigned, ",") != "20" {
		t.Fatalf("unassigned=%v err=%v", unassigned, err)
	}
	if _, err := nextSharedBudgetAssignments(campaign, "10", true); err == nil {
		t.Fatal("expected duplicate assignment rejection")
	}
	if _, err := nextSharedBudgetAssignments(campaign, "30", false); err == nil {
		t.Fatal("expected missing assignment rejection")
	}
}

func TestSearchResultsExplicitAdScope(t *testing.T) {
	account := AccountInput{Profile: "wheele", AdAccountID: "8761720"}
	service := &Service{
		manager: &v036Manager{
			responses: map[string][]appleads.Result{
				"ads/901":       {{Data: map[string]any{"id": "901", "adGroupId": "200", "creativeId": "301", "status": "ENABLED"}, Status: 200}},
				"adgroups/200":  {{Data: map[string]any{"id": "200", "campaignId": "100"}, Status: 200}},
				"campaigns/100": {{Data: searchResultsCampaign("100"), Status: 200}},
				"creatives/301": {{Data: map[string]any{"id": "301", "creativeType": "CUSTOM_PRODUCT_PAGE", "systemStatus": "VALID"}, Status: 200}},
				"creatives/302": {{Data: map[string]any{"id": "302", "creativeType": "DEFAULT_PRODUCT_PAGE", "systemStatus": "VALID"}, Status: 200}},
			},
		},
	}

	if err := service.ensureAppStoreMutation(t.Context(), account, "ads", "", map[string]any{
		"adGroupId": "200", "creativeId": "301", "name": "CPP Ad", "status": "ENABLED",
	}, true); err != nil {
		t.Fatalf("expected Search Results CUSTOM_PRODUCT_PAGE ad create to pass, got %v", err)
	}

	err := service.ensureAppStoreMutation(t.Context(), account, "ads", "", map[string]any{
		"adGroupId": "200", "creativeId": "302", "name": "DPP Ad", "status": "ENABLED",
	}, true)
	if err == nil || !strings.Contains(err.Error(), "DEFAULT_PRODUCT_PAGE") || !strings.Contains(err.Error(), "APPSTORE_SEARCH_RESULTS") {
		t.Fatalf("expected Search Results DEFAULT_PRODUCT_PAGE ad rejection, got %v", err)
	}

	if err := service.ensureAppStoreMutation(t.Context(), account, "ads", "901", map[string]any{
		"status": "PAUSED",
	}, false); err != nil {
		t.Fatalf("expected Search Results explicit ad status update without creativeId change to pass, got %v", err)
	}
}
