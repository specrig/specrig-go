Feature: An order holds its stock

  Scenario Outline: A reservation of <count> is refused
    When <count> is reserved
    Then the reservation is refused

    Examples:
      | count |
      | 0     |
      | -1    |

  Scenario: A reservation stands when nobody hears of it
    Given a webhook that does not answer
    When an order reserves its stock
    Then the reservation stands
