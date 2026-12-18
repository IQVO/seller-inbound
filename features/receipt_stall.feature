# receipt_stall.feature: ADR 0026. A RECEIVING shipment (a partial vendor receipt) whose
# receiving made no progress for SHIPMENT_RECEIPT_STALL_GRACE (default 48h = 2 days) is flagged
# once per stall by the same overdue sweep: it stays RECEIVING, InboundShipmentArrivalOverdue is
# published in phase RECEIVING with what is still outstanding, a receipt that answers a manifest
# carton for the first time clears the stall, closing clears it, and a new stall is flagged again.
# A carton the manifest does not list is no progress: it neither clears a stall nor moves the clock.
@receipt-stall
Feature: A partly received shipment whose receiving stops is flagged

  Background:
    Given seller "S-1" is onboarded
    And node "n-1" is an active fulfillment center
    And item "item-1" has a case of 12 eaches with GTIN "00614141000036" and each GTIN "00614141000012"
    And seller "S-1" has a confirmed case-packed plan for 24 eaches of "item-1" with GTIN "00614141000036" to node "n-1"
    And the plan has an open shipment
    And the shipment has 2 case cartons of 12 eaches of "item-1" with GTIN "00614141000036"
    And the shipment is labelled and shipped
    And the vendor reports this receipt of the shipment:
      """
      {"shipmentId":"{shipment}","nodeId":"n-1","receivedAt":"2026-10-24T12:30:00Z","cartons":[
        {"sscc":"006141410000099993","status":"UNEXPECTED","items":[],"complianceCodes":[]}]}
      """

  Scenario: A partial receipt within the stall grace is not flagged
    When the service clock advances 2 days
    Then the arrival overdue sweep flags 0 shipments
    When I send GET "/inbound-shipments/{shipment}"
    Then the response field "state" is "RECEIVING"
    And the response field "lastReceiptAt" is "2026-10-24T13:00:00Z"
    And the response field "receiptStalledAt" is absent

  Scenario: A stalled receipt is flagged once with what is outstanding and stays receiving
    When the service clock advances 3 days
    Then the arrival overdue sweep flags 1 shipment
    And the arrival overdue sweep flags 0 shipments
    And the last overdue fact is in phase "RECEIVING" with 2 open cartons and 1 short line
    When I send GET "/inbound-shipments/{shipment}"
    Then the response field "state" is "RECEIVING"
    And the response field "receiptStalledAt" is "2026-10-27T13:00:00Z"
    And the outbox event types are "SellerOnboarded, InboundPlanConfirmed, InboundShipmentLabelled, InboundShipmentShipped, InboundDiscrepancyRecorded, SellerComplianceViolationRecorded, InboundShipmentArrivalOverdue"

  Scenario: Closing the shipment clears the stall
    When the service clock advances 3 days
    And the arrival overdue sweep flags 1 shipment
    And the vendor reports this receipt of the shipment:
      """
      {"shipmentId":"{shipment}","nodeId":"n-1","receivedAt":"2026-10-27T15:00:00Z","cartons":[
        {"sscc":"{sscc:1}","status":"RECEIVED","items":[{"gtin":"00614141000036","qtyEaches":12}],"complianceCodes":[]},
        {"sscc":"{sscc:2}","status":"RECEIVED","items":[{"gtin":"00614141000036","qtyEaches":12}],"complianceCodes":[]}]}
      """
    And I send GET "/inbound-shipments/{shipment}"
    Then the response field "state" is "CLOSED_WITH_DISCREPANCY"
    And the response field "receiptStalledAt" is absent
    When the service clock advances 10 days
    Then the arrival overdue sweep flags 0 shipments

  Scenario: Receiving progress clears the stall and a new stall is flagged again
    When the service clock advances 3 days
    And the arrival overdue sweep flags 1 shipment
    And the vendor reports this receipt of the shipment:
      """
      {"shipmentId":"{shipment}","nodeId":"n-1","receivedAt":"2026-10-27T15:00:00Z","cartons":[
        {"sscc":"{sscc:1}","status":"RECEIVED","items":[{"gtin":"00614141000036","qtyEaches":12}],"complianceCodes":[]}]}
      """
    And I send GET "/inbound-shipments/{shipment}"
    Then the response field "state" is "RECEIVING"
    And the response field "lastReceiptAt" is "2026-10-27T13:00:00Z"
    And the response field "receiptStalledAt" is absent
    When the service clock advances 3 days
    Then the arrival overdue sweep flags 1 shipment
    And the last overdue fact is in phase "RECEIVING" with 1 open carton and 1 short line

  Scenario: A carton the manifest does not list neither clears the stall nor restarts its clock
    When the service clock advances 3 days
    And the arrival overdue sweep flags 1 shipment
    And the vendor reports this receipt of the shipment:
      """
      {"shipmentId":"{shipment}","nodeId":"n-1","receivedAt":"2026-10-27T15:00:00Z","cartons":[
        {"sscc":"006141410000099986","status":"UNEXPECTED","items":[],"complianceCodes":[]}]}
      """
    And I send GET "/inbound-shipments/{shipment}"
    Then the response field "state" is "RECEIVING"
    And the response field "lastReceiptAt" is "2026-10-24T13:00:00Z"
    And the response field "receiptStalledAt" is "2026-10-27T13:00:00Z"
    When the service clock advances 3 days
    Then the arrival overdue sweep flags 0 shipments
