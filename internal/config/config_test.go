package config

import "testing"

func TestValidatePositiveIntEnv(t *testing.T) {
	t.Setenv("MHY_TEST_POSITIVE_INT", "12")
	if err := ValidatePositiveIntEnv("MHY_TEST_POSITIVE_INT"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MHY_TEST_POSITIVE_INT", "0")
	if err := ValidatePositiveIntEnv("MHY_TEST_POSITIVE_INT"); err == nil {
		t.Fatal("zero should be rejected")
	}
	t.Setenv("MHY_TEST_POSITIVE_INT", "bad")
	if err := ValidatePositiveIntEnv("MHY_TEST_POSITIVE_INT"); err == nil {
		t.Fatal("non-integer should be rejected")
	}
}
