Feature: Paying

  Rule: The customer is told what became of the payment

    Scenario: A payment with no answer may have gone through, and the customer is told so
      When the connection breaks while the payment is sent
      Then the customer is told the payment may have gone through

  Rule: A session that is over is said once, on the page the customer is on

    Scenario: The cabinet asks to sign in again and comes back
      Given a session that is over
      When the customer opens the cabinet
      Then they are asked to sign in
