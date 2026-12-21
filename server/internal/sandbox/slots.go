package sandbox

// ExecutionSlots bounds both the hosted job dispatcher and the independent
// single-use sandbox workers. Leave excess jobs in the durable queue until a
// slot is free, before starting their execution budgets.
const ExecutionSlots = 4
