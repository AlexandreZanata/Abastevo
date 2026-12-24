#!/usr/bin/env python3
"""Print the xcodebuild test selection of one iOS leg.

Every leg builds the app and runs its own part on its own simulator, because
the walks over the pages take most of the time and none needs another's result.
GitHub runs five macOS jobs at a time for this account: three legs and the two
device jobs of ios.yml fill them, and a sixth would wait for the first to end.
"rest" runs everything that no other leg names, so a new test is never left out.
"""
import sys

WALKS = "AnpFuelUITests/FirstLaunchUITests/"
LEGS = {
    "company": (
        "testCompanyTripPagesForVisualReview", "testCompanyCostPagesForVisualReview", "testCompanyRecordPagesForVisualReview",
        "testEveryTabOpensWithAccessibilityTextInTheDarkTheme", "testVehiclePagesForVisualReview",
    ),
    "inner": (
        "testFirstRunReachesEveryTabInPortuguese",
        "testInnerPagesForVisualReview", "testInnerProfilePagesForVisualReview", "testInnerMapPagesForVisualReview",
        "testMainScreensWithPricesForVisualReview",
        "testCoinsForVisualReview", "testCoinsInvitationAndPauseForVisualReview",
    ),
}


def selection(leg):
    if leg == "rest":
        return [f"-skip-testing:{WALKS}{name}" for names in LEGS.values() for name in names]
    return [f"-only-testing:{WALKS}{name}" for name in LEGS[leg]]


if __name__ == "__main__":
    if len(sys.argv) != 2 or sys.argv[1] not in (*LEGS, "rest"):
        sys.exit("usage: ios-test-leg.py " + "|".join((*LEGS, "rest")))
    print(" ".join(selection(sys.argv[1])))
