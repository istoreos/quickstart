package deviceidentity

import "testing"

func TestInstanceRequiresCanonicalKernelFacts(t *testing.T) {
	valid := Instance{BootID: "f3429b87-f81b-4f98-92fa-38b52981b6de", Sequence: "9007199254740993", Number: "8:32", Bytes: "17179869184", Sector: "512"}
	key, err := valid.Key()
	if err != nil || !IsInstanceKey(key) || key != "boot:"+valid.BootID+":9007199254740993:8:32" {
		t.Fatal("kernel instance lost integer precision", key, err)
	}
	for _, mutate := range []func(*Instance){
		func(i *Instance) { i.BootID = "not-a-boot" },
		func(i *Instance) { i.Sequence = "01" },
		func(i *Instance) { i.Sequence = "18446744073709551616" },
		func(i *Instance) { i.Number = "08:32" },
		func(i *Instance) { i.Number = "0:0" },
		func(i *Instance) { i.Bytes = "513" },
		func(i *Instance) { i.Sector = "0" },
	} {
		bad := valid
		mutate(&bad)
		if key, err := bad.Key(); err == nil || key != "" {
			t.Fatal("invalid native proof qualified", bad, key)
		}
	}
}
