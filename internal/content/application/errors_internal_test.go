package application

import (
	"errors"
	"strings"
	"testing"
)

// N-67: every code an outbound adapter may report through a port has a fixed
// detail, and the cause is reachable without entering the message.
func TestEveryPortCodeHasAFixedDetailAndKeepsItsCause(t *testing.T) {
	cause := errors.New("zzzTheAdapterSawThis")
	for _, code := range []Code{
		CodeAdmissionUnverified, CodeAdmissionUnavailable, CodeAdmissionRefused, CodeAdmissionMalformed,
	} {
		err := PortError(code, cause)
		if err.Detail == "" || err.Detail != portDetails[code] {
			t.Errorf("%s: detail %q is not its fixed detail", code, err.Detail)
		}
		if strings.Contains(err.Error(), "zzz") {
			t.Errorf("%s: the message carries the cause: %s", code, err)
		}
		if !errors.Is(err, cause) || !errors.Is(err, &Error{Code: code}) {
			t.Errorf("%s: the code or the cause is not reachable through errors.Is", code)
		}
	}
	if len(portDetails) != 4 {
		t.Errorf("portDetails has %d codes; this test names 4", len(portDetails))
	}
}
