Feature: A customer is refunded

  Rule: No more is refunded than was paid

    Scenario: A refund above the payment is refused
      Given an order paid
      When more than its payment is refunded
      Then the refund is refused
