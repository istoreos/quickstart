package hotplug

import "regexp"

var kernelBlockName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.!-]{0,127}$`)
var compactLVMID = regexp.MustCompile(`^[A-Za-z0-9]{32}$`)
