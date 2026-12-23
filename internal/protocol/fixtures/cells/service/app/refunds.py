def refund(order, amount, bank):
    if order.paid_days_ago > 30:
        raise TooLate(order)
    if amount > order.total:
        raise TooMuch(order)
    try:
        bank.refund(order, amount)
    except Timeout:
        order.refund_unknown()
        return None
    return order.refunded(amount)


def refund_all(orders, bank):
    return [refund(o, o.total, bank) for o in orders]
