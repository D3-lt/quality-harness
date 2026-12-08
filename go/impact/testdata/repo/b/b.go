package b

import "fixture/a"

func UseAdd() int { return a.Add(1, 1) }

func Other() int { return a.Sub(2, 1) }
