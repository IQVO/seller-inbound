# arrival_overdue.feature: ADR 0025. A SHIPPED shipment with no receipt strictly after
# shippedAt + SHIPMENT_ARRIVAL_GRACE (default 120h = 5 days) is flagged overdue once: the
# shipment stays SHIPPED, InboundShipmentArrivalOverdue is published, and a late receipt
# is still accepted.
@arrival-overdue
Feature: An in-transit shipment past its expected arrival is flagged overdue

  Background:
    Given seller "S-1" is onboarded
    And node "n-1" is an active fulfillment center
    And item "item-1" has a case of 12 eaches with GTIN "00614141000036" and each GTIN "00614141000012"
    And seller "S-1" has a confirmed case-packed plan for 12 eaches of "item-1" with GTIN "00614141000036" to node "n-1"
    And the plan has an open shipment
    And the shipment has 1 case carton of 12 eaches of "item-1" with GTIN "00614141000036"
    And the shipment is labelled and shipped

  Scenario: A shipment still within its grace is not overdue
    When the service clock advances 5 days
    Then the arrival overdue sweep flags 0 shipments
    When I send GET "/inbound-shipments/{shipment}"
    Then the response field "state" is "SHIPPED"
    And the response field "arrivalOverdueAt" is absent
    And the outbox event types are "SellerOnboarded, InboundPlanConfirmed, InboundShipmentLabelled, InboundShipmentShipped"

  Scenario: A shipment past its grace is flagged once and stays in transit
    When the service clock advances 6 days
    Then the arrival overdue sweep flags 1 shipment
    And the arrival overdue sweep flags 0 shipments
    When I send GET "/inbound-shipments/{shipment}"
    Then the response field "state" is "SHIPPED"
    And the response field "arrivalOverdueAt" is "2026-10-30T13:00:00Z"
    And the outbox event types are "SellerOnboarded, InboundPlanConfirmed, InboundShipmentLabelled, InboundShipmentShipped, InboundShipmentArrivalOverdue"

  Scenario: A late receipt after the flag still closes the shipment and the flag is kept
    When the service clock advances 6 days
    And the arrival overdue sweep flags 1 shipment
    And the vendor reports this receipt of the shipment:
      """
      {"shipmentId":"{shipment}","nodeId":"n-1","receivedAt":"2026-11-01T09:30:00Z","cartons":[{"sscc":"{sscc:1}","status":"RECEIVED","items":[{"gtin":"00614141000036","qtyEaches":12}],"complianceCodes":[]}]}
      """
    And I send GET "/inbound-shipments/{shipment}"
    Then the response field "state" is "CLOSED"
    And the response field "arrivalOverdueAt" is "2026-10-30T13:00:00Z"
    And the outbox event types are "SellerOnboarded, InboundPlanConfirmed, InboundShipmentLabelled, InboundShipmentShipped, InboundShipmentArrivalOverdue, InboundShipmentReceived"
