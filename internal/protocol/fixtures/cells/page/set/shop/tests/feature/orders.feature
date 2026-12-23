Feature: A customer reads their orders

  Rule: A customer sees only their own orders

    Scenario: Another customer's order is not found
      Given an order of another customer
      When the customer opens it
      Then it is not found
