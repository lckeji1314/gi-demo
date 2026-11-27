package main

// orderDuplicateActiveSQL keeps duplicate protection on orders that can still
// occupy the same upstream slot. dockstatus=4 is the terminal cancelled/refunded
// state after the refund has been settled back to the user. An order whose status
// says "已退款" but is still dockstatus=1 remains protected until settlement.
const orderDuplicateActiveSQL = " AND COALESCE(dockstatus, '') <> '4'"
