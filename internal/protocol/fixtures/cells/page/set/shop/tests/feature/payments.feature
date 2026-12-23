Feature: A customer pays for an order

  Rule: Only an order awaiting payment can be paid

    Scenario Outline: An order that is <state> takes no payment
      Given an order that is <state>
      When the customer pays for it
      Then the payment is refused

      Examples:
        | state     |
        | cancelled |
        | paid      |

  Rule: An order is charged once, however many times the customer pays

    Scenario: Paying twice charges the customer once
      Given an order awaiting payment
      When the customer pays for it twice
      Then the provider is asked to charge once
