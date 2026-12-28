package features_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/cucumber/godog"
)

const typeApplicationApproved = "com.retailnetwork.partner.partner-onboarding.partnerapplication.PartnerApplicationApproved"

// registerApplicationSteps feeds partner-onboarding's approval to the real
// application consumer (ADR 0028).
func registerApplicationSteps(sc *godog.ScenarioContext, w *world) {
	sc.Step(`^partner-onboarding approves "([^"]*)" as "([^"]*)" for lanes "([^"]*)"$`, func(partner, name, lanes string) error {
		data, err := json.Marshal(map[string]any{"applicationId": "app-1", "partnerId": partner, "legalName": name,
			"lanes": strings.Split(lanes, ", "), "approvedAt": "2026-10-24T13:00:00Z"})
		if err != nil {
			return err
		}
		w.feedErr = w.feed(w.applic, typeApplicationApproved, "app-1", string(data))
		return nil
	})
	sc.Step(`^the approval is processed$`, func() error {
		return w.feedErr
	})
	sc.Step(`^the approval is dead-lettered$`, func() error {
		if w.feedErr == nil {
			return errors.New("the approval was accepted")
		}
		return nil
	})
	sc.Step(`^seller "([^"]*)" does not exist$`, func(id string) error {
		if err := w.write(http.MethodPost, "/sellers/"+id+"/reinstatements", ""); err != nil || w.status != http.StatusNotFound {
			return fmt.Errorf("want 404: %w %d %s", err, w.status, w.body)
		}
		return nil
	})
}
