# What CreateInboundPlan refuses from the local copy of offer-availability's
# catalogue (ADR 0029): an item the copy does not know, and a case-packed line
# that is not a whole number of cases.
Feature: An inbound plan only names known items in whole cases

  Background:
    Given seller "S-1" is onboarded
    And node "n-1" is an active fulfillment center
    And item "item-1" has a case of 12 eaches with GTIN "00614141000036" and each GTIN "00614141000012"

  Scenario Outline: A case-packed line is a whole number of cases
    When I send POST "/inbound-plans" with:
      """
      {"sellerId":"S-1","destinationNodeId":"n-1","packingOption":"CASE_PACKED","lines":[{"catalogItemId":"item-1","gtin":"00614141000036","qtyEaches":<qty>}]}
      """
    Then the response status is 422
    And the problem type is "case-qty-mismatches-gtin"

    Examples:
      | qty |
      | 1   |
      | 13  |
      | 25  |

  Scenario: A case-packed line names the GTIN of an active case level
    When I send POST "/inbound-plans" with:
      """
      {"sellerId":"S-1","destinationNodeId":"n-1","packingOption":"CASE_PACKED","lines":[{"catalogItemId":"item-1","gtin":"00614141000012","qtyEaches":24}]}
      """
    Then the response status is 422
    And the problem type is "case-qty-mismatches-gtin"

  Scenario: An item the catalogue copy does not know is refused until its event arrives
    When I send POST "/inbound-plans" with:
      """
      {"sellerId":"S-1","destinationNodeId":"n-1","packingOption":"INDIVIDUAL","lines":[{"catalogItemId":"item-404","gtin":"00614141000012","qtyEaches":5}]}
      """
    Then the response status is 422
    And the problem type is "unknown-catalog-item"
    Given offer-availability created item "item-404"
    When I send POST "/inbound-plans" with:
      """
      {"sellerId":"S-1","destinationNodeId":"n-1","packingOption":"INDIVIDUAL","lines":[{"catalogItemId":"item-404","gtin":"00614141000012","qtyEaches":5}]}
      """
    Then the response status is 201
