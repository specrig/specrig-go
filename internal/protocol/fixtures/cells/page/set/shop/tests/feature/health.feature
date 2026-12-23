Feature: The service says it is up

  Scenario: The service is up
    When its health is asked for
    Then it is up
