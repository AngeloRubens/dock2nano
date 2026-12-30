package trace

import (
	"reflect"
	"testing"
)

func TestListeningPortsLeavesOutTheDNSOfDocker(t *testing.T) {
	// 127.0.0.11 is left out; the other loopback addresses (127.0.0.1, 127.0.0.53, ::1,
	// ::ffff:127.0.0.1) and every address that is not loopback stay
	tcp := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0B00007F:98F5 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1 1 0
   1: 0100007F:0016 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 2 1 0
   2: 3500007F:0035 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 3 1 0
   3: 020012AC:0CEA 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 4 1 0
`
	if got, want := ListeningPorts(tcp), []int{22, 53, 3306}; !reflect.DeepEqual(got, want) {
		t.Errorf("ListeningPorts(tcp) = %v, want %v", got, want)
	}
	tcp6 := `  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0000000000000000FFFF00000B00007F:98F5 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 5 1 0
   1: 0000000000000000FFFF00000100007F:1F90 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 6 1 0
   2: 00000000000000000000000001000000:0050 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 7 1 0
`
	if got, want := ListeningPorts(tcp6), []int{8080, 80}; !reflect.DeepEqual(got, want) {
		t.Errorf("ListeningPorts(tcp6) = %v, want %v", got, want)
	}
}
