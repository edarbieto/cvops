package main

import "testing"

func TestIdentify(t *testing.T) {
	for text, want := range map[string]string{
		"Apache License\n   Version 2.0, January 2004":                                                    "Apache-2.0",
		"MIT License\n\nPermission is hereby granted, free of charge, to any person":                      "MIT",
		"Redistribution and use in source and binary forms ... Neither the name of Google":                "BSD-3-Clause",
		"Redistribution and use in source and binary forms, with or without\nmodification, are permitted": "BSD-2-Clause",
		"Mozilla Public License Version 2.0\n==================================":                          "MPL-2.0",
		"GNU GENERAL PUBLIC LICENSE\n Version 3, 29 June 2007":                                            "",
		"": "",
	} {
		if got := identify(text); got != want {
			t.Errorf("identify(%.40q) = %q, want %q", text, got, want)
		}
	}
	if allowed["GPL-3.0-only"] || !allowed["BSD-3-Clause"] {
		t.Fatal("allowed list")
	}
}
