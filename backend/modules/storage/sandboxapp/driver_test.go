package sandboxapp

import "testing"

func TestBootSourceDoesNotDependOnRuntimeLoadedDriver(t *testing.T) {
	for _, tc := range []struct {
		name         string
		wanted, base []string
		builtin      string
		valid        bool
	}{
		{"same early SATA chain", []string{"sd", "ata_piix"}, []string{"sd", "ata_piix"}, "", true},
		{"NVMe builtin", []string{"nvme"}, []string{"sd", "ata_piix"}, "kernel/drivers/nvme/host/nvme-core.ko\nkernel/drivers/nvme/host/nvme.ko\n", true},
		{"warm NVMe module insufficient", []string{"nvme"}, []string{"sd"}, "", false},
		{"unknown bridge", []string{"nvme", "unknown_hba"}, []string{"sd"}, "kernel/drivers/nvme/host/nvme.ko", false},
		{"hyphen module normalized", []string{"usb_storage"}, []string{"sd"}, "kernel/drivers/usb/storage/usb-storage.ko", true},
		{"filename substring cannot prove driver", []string{"nvme"}, []string{"sd"}, "kernel/drivers/nvme/host/nvme-core.ko", false},
		{"unknown device chain", nil, []string{"sd"}, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := driversAvailable(tc.wanted, tc.base, tc.builtin); (err == nil) != tc.valid {
				t.Fatal(err)
			}
		})
	}
}
