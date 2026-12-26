package application

import (
	"fmt"
	"strings"
	"testing"
)

func TestOfflineCommandRequiresAStableActionAndTarget(t *testing.T) {
	const key = "59175bf0-7419-426a-bab7-260fb93bea72"
	const target = "6f234976-3e25-4dfb-ae85-1d998bebf809"
	valid := []OfflineCommand{
		{Kind: OfflineComment, Key: key, Target: target, Product: "GASOLINE_REGULAR", Value: strings.Repeat("ã", 280)},
		{Kind: OfflineVote, Key: key, Target: target, Revision: 1, Value: "VALID"},
		{Kind: OfflineReport, Key: key, Target: target, Revision: 2, Value: strings.Repeat("界", ReportMaxReasonChars)},
	}
	for _, c := range valid {
		if err := c.Validate(); err != nil {
			t.Fatal("valid offline command refused", c.Kind, err)
		}
		if got := fmt.Sprintf("%+v %#v", c, c); strings.Contains(got, c.Value) || strings.Contains(got, key) {
			t.Fatal("command logged private fields")
		}
		for _, mutate := range []func(*OfflineCommand){
			func(c *OfflineCommand) { c.Key = strings.ToUpper(c.Key) },
			func(c *OfflineCommand) { c.Key = "00000000-0000-0000-0000-000000000000" },
			func(c *OfflineCommand) { c.Target = "../target" },
			func(c *OfflineCommand) { c.Kind = "reply" },
			func(c *OfflineCommand) { c.Value = "  " },
			func(c *OfflineCommand) { c.Value += "x" },
			func(c *OfflineCommand) {
				if c.Revision == 0 {
					c.Revision = 1
				} else {
					c.Revision = 0
				}
			},
			func(c *OfflineCommand) {
				if c.Product == "" {
					c.Product = "other"
				} else {
					c.Product = ""
				}
			},
		} {
			invalid := c
			mutate(&invalid)
			if invalid.Validate() == nil {
				t.Fatal("invalid offline command admitted", c.Kind)
			}
		}
	}
}
