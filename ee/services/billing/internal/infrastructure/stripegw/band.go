package stripegw

import (
	"errors"
	"fmt"
	"strings"
)

type Band string

const (
	BandTest Band = "test"
	BandLive Band = "live"
)

var ErrBandMismatch = errors.New("the deployment band disagrees with the Stripe key's livemode")

func ParseBand(s string) (Band, error) {
	switch Band(strings.ToLower(strings.TrimSpace(s))) {
	case BandTest:
		return BandTest, nil
	case BandLive:
		return BandLive, nil
	case "":
		return "", errors.New("no deployment band declared")
	}
	return "", fmt.Errorf("unknown deployment band %q: expected \"test\" or \"live\"", s)
}

func BandOfKey(key string) Band {
	k := strings.TrimSpace(key)
	switch {
	case strings.HasPrefix(k, "sk_live_"), strings.HasPrefix(k, "rk_live_"):
		return BandLive
	case strings.HasPrefix(k, "sk_test_"), strings.HasPrefix(k, "rk_test_"):
		return BandTest
	}
	return ""
}

func BandOfPublishableKey(key string) Band {
	k := strings.TrimSpace(key)
	switch {
	case strings.HasPrefix(k, "pk_live_"):
		return BandLive
	case strings.HasPrefix(k, "pk_test_"):
		return BandTest
	}
	return ""
}

func VerifyPublishableKeyBand(declared Band, key string) error {
	if declared != BandTest && declared != BandLive {
		return fmt.Errorf("%w: no valid deployment band was declared", ErrBandMismatch)
	}
	actual := BandOfPublishableKey(key)
	if actual == "" {
		return fmt.Errorf("%w: the configured Stripe publishable key does not begin with pk_test_/pk_live_, "+
			"so its band cannot be read; refusing to guess", ErrBandMismatch)
	}
	if actual != declared {
		return fmt.Errorf("%w: band is %q and the publishable key is %q", ErrBandMismatch, declared, actual)
	}
	return nil
}

func VerifyBandAgainstKey(declared Band, key string) error {
	if declared != BandTest && declared != BandLive {
		return fmt.Errorf("%w: no valid deployment band was declared", ErrBandMismatch)
	}
	actual := BandOfKey(key)
	if actual == "" {
		return fmt.Errorf(
			"%w: the configured Stripe secret key does not begin with sk_test_/sk_live_/rk_test_/rk_live_, "+
				"so its band cannot be read; refusing to guess", ErrBandMismatch)
	}
	if actual != declared {
		return fmt.Errorf("%w: band is %q and the key is %q — %s",
			ErrBandMismatch, declared, actual, bandMismatchConsequence(declared, actual))
	}
	return nil
}

func bandMismatchConsequence(declared, actual Band) string {
	if declared == BandLive && actual == BandTest {
		return "a live deployment holding a test key records revenue that does not exist, " +
			"and the discrepancy surfaces only in a later reconciliation"
	}
	return "a test deployment holding a live key charges real customers"
}
