package paths

import (
	"strings"
	"testing"
)

func TestARefusedFileNamesThePlaceOfItsFirstError(t *testing.T) {
	_, err := Read("src/Broken.php", "<?php\n$a = 1;\n  $b = ;\n$c = ;\n")
	if err == nil || !strings.Contains(err.Error(), "src/Broken.php:3:8: ") {
		t.Errorf("got %v, want the third line and its eighth column", err)
	}
}
