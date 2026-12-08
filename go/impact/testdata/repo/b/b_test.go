package b

import (
	"testing"

	"fixture/a"
)

func TestUseAdd(t *testing.T) { _ = UseAdd() }
func TestOther(t *testing.T)  { _ = Other() }
func TestDirect(t *testing.T) { _ = a.Add(0, 0) }
