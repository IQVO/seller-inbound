Feature: Sellers onboarded from approved partner applications
  An approved partner application with the SELLER lane creates the seller
  account under the requested partner id. An account that already exists is
  never changed.

  Scenario: An approved seller application onboards the seller
    When partner-onboarding approves "P-1" as "Acme Goods" for lanes "SELLER"
    Then the approval is processed
    And the outbox event types are "SellerOnboarded"
    When I send POST "/sellers/P-1/reinstatements"
    Then the response status is 200
    And the response field "name" is "Acme Goods"
    And the response field "state" is "ACTIVE"

  Scenario: An application for both lanes onboards the seller too
    When partner-onboarding approves "P-1" as "Acme Goods" for lanes "SELLER, VENDOR"
    Then the approval is processed
    And the outbox event types are "SellerOnboarded"

  Scenario: A vendor-only application is not a seller
    When partner-onboarding approves "P-1" as "Acme Goods" for lanes "VENDOR"
    Then the approval is processed
    And seller "P-1" does not exist

  Scenario: An existing account is left unchanged
    Given seller "P-1" is onboarded
    And seller "P-1" is suspended
    When partner-onboarding approves "P-1" as "Another Name" for lanes "SELLER"
    Then the approval is processed
    And the outbox event types are "SellerOnboarded, SellerSuspended"
    When I send POST "/sellers/P-1/suspensions"
    Then the response field "name" is "Seller P-1"
    And the response field "state" is "SUSPENDED"

  Scenario: An approval with an invalid partner id is dead-lettered
    When partner-onboarding approves "not valid" as "Acme Goods" for lanes "SELLER"
    Then the approval is dead-lettered
