"""R-ARCH-01 to R-ARCH-06 (docs/architecture/android.md), read from the build
files and the sources: needs no Gradle, so it runs in the quick verification."""
import pathlib
import re
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[2]
UI = "app/src/main/kotlin/com/anpfuel/app/ui"

# R-ARCH-04 names :application and :data. The app also uses these four.
MORE_MODULES_OF_THE_APP = {":domain", ":maps:engine", ":app:credential-google", ":app:ads-admob"}

# R-ARCH-05 is broken by these imports. The list may only shrink: take a line
# out when its file stops using the class, and never add one.
REPOSITORIES_IN_THE_UI = {
    "auth/AuthViewModel.kt": {"OwnerLocalErasure"},
    "charging/ChargingExploreScreen.kt": {"DiscoveryRow", "PlaceDetail"},
    "charging/ChargingExploreViewModel.kt": {"ChargingDiscoveryRepository", "DiscoveryRow", "PlaceDetail"},
    "driver/DriverHubViewModel.kt": {"DriverLocalStore"},
    "driver/work/DriverGpsService.kt": {"DriverLocalStore"},
    "driver/work/DriverWorkViewModel.kt": {"DriverLocalStore"},
    "map/MapDiscoveryModule.kt": {"ChargingDiscoveryRepository"},
    "map/MapRegionServices.kt": {"NetworkConnectivityRepositoryImpl"},
    "stations/StationPageViewModel.kt": {"ChargingDiscoveryRepository", "PlaceDetail"},
}


def modules():
    names = re.findall(r'include\("([^"]+)"\)', (ROOT / "settings.gradle.kts").read_text(encoding="utf-8"))
    return {name: (ROOT / name.strip(":").replace(":", "/") / "build.gradle.kts").read_text(encoding="utf-8") for name in names}


def shipped(build):
    """The dependencies of the product: what only the tests use is left out."""
    block = re.search(r"^dependencies \{$(.*?)^\}$", build, re.M | re.S)
    lines = (re.sub(r"//.*", "", line).strip() for line in (block.group(1) if block else "").splitlines())
    return [line for line in lines if line and not re.match(r'(?:add\("\w+)?(?:android)?[tT]est', line)]


def projects(build):
    return set(re.findall(r'project\((?:path = )?"([^"]+)"', "\n".join(shipped(build))))


def sources(folder):
    return {path: path.read_text(encoding="utf-8") for path in sorted((ROOT / folder).rglob("*.kt"))}


class AndroidArchitectureTest(unittest.TestCase):
    def test_the_domain_depends_on_nothing(self):
        """R-ARCH-01: no module, and no library either."""
        self.assertEqual([], shipped(modules()[":domain"]))

    def test_dependencies_point_inward(self):
        """R-ARCH-01: nothing uses the app, and only the app uses the data."""
        users = {name: projects(build) for name, build in modules().items()}
        self.assertEqual({":domain"}, users[":maps:engine"])
        self.assertEqual(set(), users[":app:credential-google"] | users[":app:ads-admob"])
        self.assertEqual([], [name for name, used in users.items() if ":app" in used])
        self.assertEqual([":app"], [name for name, used in users.items() if ":data" in used])

    def test_the_application_depends_on_the_domain_only(self):
        """R-ARCH-02"""
        self.assertEqual({":domain"}, projects(modules()[":application"]))

    def test_the_data_depends_on_the_domain_and_the_application(self):
        """R-ARCH-03"""
        self.assertEqual({":domain", ":application"}, projects(modules()[":data"]))

    def test_the_app_takes_no_new_module(self):
        """R-ARCH-04"""
        self.assertEqual({":application", ":data"} | MORE_MODULES_OF_THE_APP, projects(modules()[":app"]))

    def test_no_more_screens_use_a_repository_of_the_data(self):
        """R-ARCH-05"""
        found = {}
        for path, text in sources(UI).items():
            if used := set(re.findall(r"\bcom\.anpfuel\.data\.repository\.(\w+|\*)", text)):
                found[str(path.relative_to(ROOT / UI))] = used
        self.assertEqual(REPOSITORIES_IN_THE_UI, found)

    def test_the_repository_ports_live_in_the_domain(self):
        """R-ARCH-06"""
        port = re.compile(r"^[ \t]*(?:\w+ )*interface (\w*Repository)\b", re.M)
        outside = [name for module in ("application", "data", "app", "maps/engine") for text in sources(f"{module}/src/main").values()
                   for name in port.findall(text)]
        self.assertEqual([], outside)
        domain = {path.parent.name for path, text in sources("domain/src/main").items() if port.search(text)}
        self.assertIn("repository", domain)


if __name__ == "__main__":
    unittest.main()
