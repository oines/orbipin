package sandbox

// Relay forwards a single exchange, never parsing attacker-controlled JSON
// inside the supervisor. Only report success after runsc confirms guest exit.
func Relay(client, worker *Wire, spec []byte, wait func() error) error {
	if err := worker.Write(Execute, spec); err != nil {
		return err
	}
	for n := 0; n <= MaxCalls; n++ {
		kind, body, err := worker.Read()
		if err != nil {
			return err
		}
		switch kind {
		case Finish, Rendered:
			if kind == Finish && len(body) > 2048 {
				return ErrProtocol
			}
			if kind == Rendered && (n != 0 || len(body) == 0 || len(body) > MaxRenderBytes) {
				return ErrProtocol
			}
			if err := wait(); err != nil {
				return err
			}
			return client.Write(kind, body)
		case Call:
			if n == MaxCalls {
				return ErrQuota
			}
			if err := client.Write(Call, body); err != nil {
				return err
			}
			kind, data, err := client.Read()
			if err != nil {
				return err
			}
			if kind != Reply {
				return ErrProtocol
			}
			if err := worker.Write(Reply, data); err != nil {
				return err
			}
		default:
			return ErrProtocol
		}
	}
	return ErrQuota
}
