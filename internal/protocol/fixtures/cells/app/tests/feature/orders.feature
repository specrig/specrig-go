Feature: The customer's orders

  Rule: An order is paid once, however many times the customer presses

    Scenario: Pressing "Pay" twice sends one payment
      Given an order awaiting payment
      When the customer presses "Pay" twice
      Then one payment is sent
