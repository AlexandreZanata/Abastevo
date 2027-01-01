#!/usr/bin/env python3
"""Static, structural, and contract-parity verifier for iosApp/ on Linux and macOS."""

import hashlib
import json
from pathlib import Path
import plistlib
import re
import unittest
import xml.etree.ElementTree as ET

ROOT = Path(__file__).resolve().parents[2]
IOS_ROOT = ROOT / "iosApp"


class IosAppIntegrityTests(unittest.TestCase):
    def test_forum_opens_only_the_confirmed_source_and_keeps_texts_plain(self):
        """B-BR-FOR-12: no page inside the app, no link inside a text, one opening after the question."""
        files = {path.name: path.read_text(encoding="utf-8") for path in (IOS_ROOT / "Sources/AnpFuelShell").glob("Forum*.swift")}
        self.assertGreater(len(files), 3)
        forbidden = r"WKWebView|SFSafariViewController|AttributedString|LocalizedStringKey|\bLink\(|\bText\(\"\\\("
        self.assertEqual([(name, found) for name, text in files.items() for found in re.findall(forbidden, text)], [])
        opening = [(name, line.strip()) for name, text in files.items() for line in text.splitlines()
                   if re.search(r"\bopenURL\(|UIApplication\.shared\.open", line)]
        self.assertEqual(opening, [("ForumLook.swift",
                                    'Button(String(localized: "android.forum_external_link_dialog_confirm")) { openURL(url) }')])
        source = files["ForumLook.swift"]
        question = source.split('"android.forum_external_link_dialog_message"', 1)[1].split("))", 1)[0]
        self.assertIn("url.host()", question)
        self.assertRegex(source, r"guard ForumSafeLinks\.isAllowedHttpsLink\(source\.url\), let url = URL\(string: source\.url\) else \{"
                                 r"\s+isRefused = true\s+return\s+\}\s+confirming = url\n")
        self.assertEqual(re.findall(r"confirming = (?!nil)\w+", source), ["confirming = url"])

    def test_the_account_deletion_says_to_cancel_the_store_subscription(self):
        """B-BR-STORE-09: everybody reads the warning before deleting, and the app opens the page of the App Store."""
        shell = IOS_ROOT / "Sources/AnpFuelShell"
        account = (shell / "ProfileTabViews.swift").read_text(encoding="utf-8")
        notes = account.split("private var deletionNotes: [String] {", 1)[1].split("\n    }\n", 1)[0]
        self.assertTrue(notes.endswith('return notes + [String(localized: "premium.delete_warning")]'), notes)
        self.assertEqual(notes.count("return"), 1)
        question = account.split("isPresented: $confirmDelete", 1)[1].split("message:", 1)
        self.assertEqual(question[1].split("\n", 2)[1].strip(), 'Text(deletionNotes.joined(separator: "\\n\\n"))')
        catalog = json.loads((shell / "Localizable.xcstrings").read_text(encoding="utf-8"))["strings"]["premium.delete_warning"]
        said = {language: unit["stringUnit"]["value"] for language, unit in catalog["localizations"].items()}
        self.assertEqual(len(said), 8)
        self.assertIn("Cancele a assinatura na loja", said["pt-BR"])
        self.assertIn("Cancel your subscription in the store", said["en"])
        self.assertEqual(len(set(said.values())), len(said), "a language repeats the text of another")
        premium = (shell / "PremiumPageViews.swift").read_text(encoding="utf-8")
        self.assertIn(".manageSubscriptionsSheet(isPresented: $model.showManageSheet)", premium)
        row = 'PremiumActionRow(icon: "storefront", title: String(localized: "premium.manage_app_store"), trailing: "open_in_new") {'
        self.assertEqual(premium.split(row, 1)[1].split("}", 1)[0].strip(), "model.showManageSheet = true")

    def test_home_handoff_never_serializes_private_trips_and_keeps_manual_origin_accessible(self):
        shell = IOS_ROOT / "Sources/AnpFuelShell"
        files = {path.name: path.read_text(encoding="utf-8") for path in shell.glob("*.swift")}
        storage_key = 'SceneStorage("abastevo.home.publicStation")'
        self.assertEqual([k for k, v in files.items() if storage_key in v], ["ExploreTabViews.swift"])
        carousel = files["ExploreTabViews.swift"].split("struct VehicleTankCarousel:", 1)[1].split("struct TankSkeleton:", 1)[0]
        writes = re.findall(r"^ *homeStationKey = (.+)$", carousel, flags=re.M)
        self.assertEqual(set(writes), {'""', 'key'})
        for expected in ("estimate.homeRouteKey(", "restoreHomeStation(", "onDismiss: forgetHomeStation",
                         ".onChange(of: request.owner)", "home: restoring ? .restored : .tapped"):
            self.assertIn(expected, carousel)
        for screen in ("MapTabViews.swift", "StationPageViews.swift"):
            self.assertIn("staysInApp: home != nil", files[screen])
            self.assertIn("automaticOrigin: home != .restored", files[screen])
        preview = files["ActiveNavigationViews.swift"]
        self.assertIn("automaticOrigin && !otherSession", preview)
        self.assertIn("!destination.staysInApp", preview)
        self.assertIn("android.map_route_choose_origin", preview)
        self.assertIn("draft.slot = .origin", files["RouteEditorViews.swift"])

    def test_refusals_and_empty_states_are_visible_where_the_action_started(self):
        shell = IOS_ROOT / "Sources/AnpFuelShell"
        for file, keys in {
            "EnterpriseHubViews": ["enterprise_checklists_unanswered"],
            "EnterpriseCoordinator": ["enterprise_checklists_refusal_other"],
            "EnterpriseFuelingsView": ["enterprise_fuelings_saved_receipt_not_saved"],
            "EnterpriseChecklistsView": ["enterprise_checklists_refusal_photo", "enterprise_checklists_refresh_failed",
                                         "enterprise_checklists_refusal_in_progress"],
            "LocationPickerView": ["location_empty_state", "location_search_no_matches"],
            "ForumTopicForm": ["forum_topic_title_counter", "forum_topic_body_counter"],
            "ForumDiscussionModel": ["forum_topic_not_found"],
            "AppStateViewModel": ["map25_msg_favorite_saved", "map25_msg_favorite_removed",
                                  "capture_submit_failed", "capture_retry_guidance"],
            "SavedPlacesSheetView": ["map25_msg_deleted_present"],
            "ContributionFlowModel": ["capture_pick_station", "capture_policy_unavailable", "capture_disabled",
                                      "capture_cancelled"],
            "AccountAccessViews": ["auth_error_too_many_minutes", "auth_error_other_account", "auth_error_server"],
        }.items():
            source = (shell / (file + ".swift")).read_text()
            for key in keys:
                with self.subTest(file=file, key=key):
                    self.assertTrue(f'"android.{key}"' in source)
        login = (shell / "ProfileTabViews.swift").read_text().split("struct AccountKeyLoginView", 1)[1]
        self.assertLess(login.index("AuthProgress("), login.index("Button("))
        submit = login.split("private func signIn()", 1)[1].split("private struct AuthProgress", 1)[0]
        self.assertIn("loginWithAccountKey(key)", submit)
        self.assertNotIn('key = ""', submit)
        invitation = (shell / "EnterpriseInvitationView.swift").read_text()
        self.assertIn("text: $code, isSecure: true", invitation)
        self.assertNotIn(".onChange(of: isConnected)", invitation)
        self.assertIn("retry == false", invitation)
        self.assertIn("retry == true", invitation)

    def test_optional_ads_project_does_not_change_the_default_target(self):
        from scripts.ios_ads import BASE, SAMPLE_APP, SAMPLE_UNIT, generate
        import shutil
        import tempfile

        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            shutil.copytree(IOS_ROOT / BASE, root / BASE)
            (root / "App").mkdir()
            shutil.copyfile(IOS_ROOT / "App/Info.plist", root / "App/Info.plist")
            for invalid in ["", SAMPLE_APP, SAMPLE_UNIT + "/x", SAMPLE_UNIT.replace("394025", "194025")]:
                with self.assertRaises(ValueError):
                    generate(SAMPLE_APP, invalid, root)
            ordinary = (root / BASE / "project.pbxproj").read_bytes()
            self.assertNotIn(b"GoogleMobileAds", ordinary)
            self.assertNotIn(b"GADApplicationIdentifier", (root / "App/Info.plist").read_bytes())
            variant = generate(SAMPLE_APP, SAMPLE_UNIT, root)
            ads = (variant / "project.pbxproj").read_text()
            self.assertEqual(ads.count("isa = XCRemoteSwiftPackageReference"), 2)
            self.assertEqual(ads.count("kind = exactVersion"), 2)
            self.assertIn("version = 13.13.0", ads)
            self.assertIn("version = 3.1.0", ads)
            self.assertEqual(ads.count("ABASTEVO_ADS"), 2)
            info = plistlib.loads((variant / "Info.plist").read_bytes())
            self.assertIs(info["GADDelayAppMeasurementInit"], True)
            self.assertEqual(info["AbastevoRewardedUnit"], SAMPLE_UNIT)
            self.assertNotIn(BASE, (variant / "xcshareddata/xcschemes/AnpFuel.xcscheme").read_text())
            with self.assertRaises(FileExistsError):
                generate(SAMPLE_APP, SAMPLE_UNIT, root)
            self.assertEqual(ordinary, (root / BASE / "project.pbxproj").read_bytes())

    def test_bundled_legal_articles_match_the_current_website_sources(self):
        from scripts.ios_legal_copy import generate

        asset = IOS_ROOT / "Sources/AnpFuelCore/Resources/PublishedDocuments.json"
        self.assertEqual(asset.read_text(encoding="utf-8"), generate())
        pbx = (IOS_ROOT / "AnpFuel.xcodeproj/project.pbxproj").read_text(encoding="utf-8")
        self.assertIn("PublishedDocuments.json in Resources", pbx)
        self.assertIn("Resources/PublishedDocuments.json", (IOS_ROOT / "project.yml").read_text(encoding="utf-8"))

    def test_road_costs_ship_the_android_seeds_and_pictograms(self):
        project = (IOS_ROOT / "AnpFuel.xcodeproj/project.pbxproj").read_text(encoding="utf-8")
        manifest = (IOS_ROOT / "project.yml").read_text(encoding="utf-8")
        for name in ("tolls", "operators"):
            asset = ROOT / f"data/src/main/assets/road-costs/{name}.seed"
            self.assertTrue(json.loads(asset.read_text(encoding="utf-8"))[name])
            self.assertFalse(any(IOS_ROOT.rglob(asset.name)))
            source_path = "../" + asset.relative_to(ROOT).as_posix()
            self.assertIn(f'path = "{source_path}"; sourceTree = SOURCE_ROOT;', project)
            # The app and its core tests, which read every shipped row.
            self.assertEqual(manifest.count(f"path: {source_path}"), 2)
            self.assertEqual(len(re.findall(rf"^\s*[A-F0-9]{{24}} /\* {name}\.seed in Resources \*/,", project, re.M)), 2)
        artwork = IOS_ROOT / "Assets.xcassets/Artwork"
        for kind in ("plaza", "free_flow"):
            symbol = f"abastevo-toll-{kind.replace('_', '-')}"
            for name, source in (
                (f"ic_map_toll_{kind}", ROOT / f"docs/assets/map-icons/ic_map_toll_{kind}.svg"),
                (f"ic_map_toll_{kind}_selected", ROOT / f"maps/style/symbols/{symbol}-selected.svg"),
            ):
                self.assertEqual((artwork / f"{name}.imageset/{name}.svg").read_bytes(), source.read_bytes())

    def test_city_picker_and_onboarding_share_the_android_ibge_asset(self):
        asset = ROOT / "data/src/main/assets/ibge_municipalities.json"
        rows = json.loads(asset.read_text(encoding="utf-8"))
        self.assertGreaterEqual(len(rows), 5570)
        self.assertEqual(len({row["ibgeCode"] for row in rows}), len(rows))
        self.assertEqual(len({row["state"] for row in rows}), 27)
        self.assertFalse(any(IOS_ROOT.rglob(asset.name)))

        project = (IOS_ROOT / "AnpFuel.xcodeproj/project.pbxproj").read_text(encoding="utf-8")
        manifest = (IOS_ROOT / "project.yml").read_text(encoding="utf-8")
        source_path = "../" + asset.relative_to(ROOT).as_posix()
        self.assertIn(f'path = "{source_path}"; sourceTree = SOURCE_ROOT;', project)
        self.assertEqual(manifest.count(f"path: {source_path}"), 2)
        self.assertEqual(len(re.findall(r"^\s*[A-F0-9]{24} /\* ibge_municipalities\.json in Resources \*/,", project, re.M)), 2)
        shell = IOS_ROOT / "Sources/AnpFuelShell"
        explore = (shell / "ExploreTabViews.swift").read_text(encoding="utf-8")
        picker = (shell / "LocationPickerView.swift").read_text(encoding="utf-8")
        onboarding = (shell / "OnboardingViews.swift").read_text(encoding="utf-8")
        state = (shell / "AppStateViewModel.swift").read_text(encoding="utf-8")
        root = (shell / "AnpFuelApp.swift").read_text(encoding="utf-8")
        # First run and Explore share a single manual picker, including the state filter.
        self.assertIn("viewModel.chooseSetupCity()", onboarding)
        setup = state[state.index("func chooseSetupCity()"):state.index("func finishSetup(")]
        self.assertIn("finishSetup(openPicker: true)", setup)
        self.assertIn("activeSheet = .locationPicker", setup)
        self.assertIn("if openPicker { activeSheet = .locationPicker }", state)
        self.assertIn("case .locationPicker:", root)
        self.assertIn("LocationPickerSheetView(viewModel: viewModel, linkedCity: linkedCity)", root)
        self.assertIn("viewModel.municipalityCatalog.linkedCity(state: state, slug: slug)", root)
        self.assertIn("query = linkedCity.name", picker)
        self.assertIn("viewModel.selectMunicipality(city)", picker)
        link_handler = root[root.index("private func openPublicLink"):root.index("public init(viewModel:")]
        self.assertNotIn("selectMunicipality(", link_handler)
        self.assertIn("viewModel.hasAcceptedTerms", root[root.index("private var readyLink"):root.index("private func openPublicLink")])
        self.assertIn("viewModel.municipalityCatalog.search(query: query, state: state)", picker)
        self.assertIn("municipalityCatalog.municipality(code: code)", state)
        for source in (explore, picker, onboarding, state):
            self.assertNotIn("SeedCatalog.municipalities", source)

    def test_public_explore_uses_real_sources_and_never_sample_prices(self):
        shell = IOS_ROOT / "Sources/AnpFuelShell"
        state = (shell / "AppStateViewModel.swift").read_text(encoding="utf-8")
        explore = (shell / "ExploreTabViews.swift").read_text(encoding="utf-8")
        client = (IOS_ROOT / "Sources/AnpFuelCore/AbastevoBackendClient.swift").read_text(encoding="utf-8")
        self.assertIn('"/v1/stations"', client)
        self.assertIn("/prices", client)
        self.assertNotIn("SeedCatalog.stationsFor", state)
        self.assertNotIn("SeedCatalog.officialAverage", state)
        self.assertNotIn("SeedCatalog.priceHistory", explore)
        self.assertNotIn("downloadedWeekIds.append", state)

    def test_required_core_shell_test_and_xcode_files_exist(self):
        expected_core = [
            "AbastevoBackendClient.swift",
            "AccountProviderLogin.swift",
            "CommunityOutbox.swift",
            "CommunityWriteClient.swift",
            "DeviceIdentityFlow.swift",
            "DomainModels.swift",
            "EnterpriseCanonicalJson.swift",
            "EnterpriseCompanyAccess.swift",
            "EnterpriseDeviceSync.swift",
            "EnterpriseOperations.swift",
            "EnterpriseQueue.swift",
            "EnterpriseValues.swift",
            "FeedbackDisplay.swift",
            "FeedbackFlow.swift",
            "IosLocalStore.swift",
            "IosPlatformServices.swift",
            "LedgerEntryForm.swift",
            "LedgerExactMath.swift",
            "LedgerIndicators.swift",
            "LedgerModels.swift",
            "LedgerSyncClient.swift",
            "LedgerSyncEngine.swift",
            "LocationSignals.swift",
            "PortableAnonymousProof.swift",
            "PortableAuth.swift",
            "PortableAuthFlow.swift",
            "PortableFeedback.swift",
            "PortableIdTime.swift",
            "PortableLocation.swift",
            "PortableLocationRecovery.swift",
            "PortableMoney.swift",
            "PortableOcrAndFraming.swift",
            "PortableOutboxAndSync.swift",
            "PortablePhoto.swift",
            "PortablePhotoFlow.swift",
            "PortableText.swift",
            "SignedRequestTransport.swift",
            "TankFillUseCase.swift",
            "VehicleAdmission.swift",
        ]
        for fname in expected_core:
            self.assertTrue((IOS_ROOT / "Sources/AnpFuelCore" / fname).is_file(), fname)

        expected_shell = [
            "AnpFuelApp.swift",
            "AppStateViewModel.swift",
            "CommunityPublishingViews.swift",
            "CommunityFeedViews.swift",
            "ContributionFlowModel.swift",
            "ContributionFlowViews.swift",
            "DesignSystem.swift",
            "EnterpriseCoordinator.swift",
            "EnterpriseHubViews.swift",
            "ExploreTabViews.swift",
            "FeedbackView.swift",
            "IdentityCoordinator.swift",
            "LedgerCoordinator.swift",
            "LedgerViews.swift",
            "MapTabViews.swift",
            "MyContributionsViews.swift", "StationPageViews.swift",
            "OnboardingAndTermsViews.swift",
            "ProfileHomeView.swift",
            "ProfileTabViews.swift",
        ]
        for fname in expected_shell:
            self.assertTrue((IOS_ROOT / "Sources/AnpFuelShell" / fname).is_file(), fname)

        expected_tests = [
            "CommunityOutboxTests.swift",
            "CommunityWriteWireTests.swift",
            "DomainAndFeaturesTests.swift",
            "EnterpriseAccessWireTests.swift",
            "EnterpriseCanonicalJsonTests.swift",
            "EnterpriseOperationTests.swift",
            "EnterpriseQueueTests.swift",
            "EnterpriseTransportTests.swift",
            "FeedbackDisplayTests.swift",
            "FeedbackFlowTests.swift",
            "FeedbackLifecycleTests.swift",
            "LedgerFixtures.swift",
            "LedgerMathTests.swift",
            "LedgerModelsTests.swift",
            "LedgerSyncTests.swift",
            "LocationSignalsTests.swift",
            "PortableAnonymousProofTests.swift",
            "PortableAuthFlowTests.swift",
            "PortableAuthTests.swift",
            "PortableFeedbackTests.swift",
            "PortableIdTimeTests.swift",
            "PortableLocationRecoveryTests.swift",
            "PortableLocationTests.swift",
            "PortableMoneyTests.swift",
            "PortableOcrAndFramingTests.swift",
            "PortableOutboxAndSyncTests.swift",
            "PortablePhotoFlowTests.swift",
            "PortablePhotoTests.swift",
            "PortableTextTests.swift",
            "SignedRequestTransportTests.swift",
            "TankFillUseCaseTests.swift",
        ]
        for fname in expected_tests:
            self.assertTrue((IOS_ROOT / "Tests/AnpFuelCoreTests" / fname).is_file(), fname)

        for rel in [
            "Package.swift",
            "project.yml",
            "App/Info.plist",
            "App/PrivacyInfo.xcprivacy",
            "App/AnpFuel.entitlements",
            "AnpFuel.xcodeproj/project.pbxproj",
            "AnpFuel.xcodeproj/xcshareddata/xcschemes/AnpFuel.xcscheme",
            "Assets.xcassets/AppIcon.appiconset/Contents.json",
        ]:
            self.assertTrue((IOS_ROOT / rel).is_file(), rel)

    def test_no_force_unwrap_in_core_and_background_location_is_session_scoped(self):
        force_unwrap = re.compile(r"[A-Za-z0-9_\)\]]!(?![=])")
        for swift in sorted((IOS_ROOT / "Sources/AnpFuelCore").glob("*.swift")):
            text = swift.read_text(encoding="utf-8")
            for idx, line in enumerate(text.splitlines(), 1):
                self.assertIsNone(
                    force_unwrap.search(line),
                    f"Forbidden force-unwrap pattern in {swift.name}:{idx}: {line}",
                )

        continuous = (
            "startUpdatingLocation", "allowsBackgroundLocationUpdates", "showsBackgroundLocationIndicator",
            "startMonitoringSignificantLocationChanges", "CLBackgroundActivitySession",
            "CLLocationUpdate", "liveUpdates", "CLMonitor",
        )
        allowed = {
            "Sources/AnpFuelShell/ActiveNavigationLocation.swift",
        }
        for swift in sorted((IOS_ROOT / "Sources").rglob("*.swift")):
            text = swift.read_text(encoding="utf-8")
            self.assertNotIn("requestAlwaysAuthorization", text, f"Always authorization in {swift}")
            if swift.relative_to(IOS_ROOT).as_posix() not in allowed:
                for token in continuous:
                    self.assertNotIn(token, text, f"Forbidden location token {token} in {swift}")

        adapter = (IOS_ROOT / "Sources/AnpFuelShell/ActiveNavigationLocation.swift").read_text(encoding="utf-8")
        for token in (
            "requestWhenInUseAuthorization()", "applicationState == .active", "allowsBackgroundLocationUpdates = true",
            "showsBackgroundLocationIndicator = true", "stopUpdatingLocation()", "allowsBackgroundLocationUpdates = false",
        ):
            self.assertIn(token, adapter)

    def test_swift_files_have_balanced_braces_and_parens(self):
        for swift in sorted((IOS_ROOT / "Sources").rglob("*.swift")) + sorted((IOS_ROOT / "Tests").rglob("*.swift")):
            # Quotes and URLs inside multi-line literals are content, not delimiters.
            text = re.sub(r'"""[\s\S]*?"""', '""', swift.read_text(encoding="utf-8"))
            braces = 0
            parens = 0
            in_str = False
            in_line_comment = False
            in_block_comment = False
            escaped = False
            i = 0
            while i < len(text):
                ch = text[i]
                nxt = text[i + 1] if i + 1 < len(text) else ""
                if in_line_comment:
                    if ch == "\n":
                        in_line_comment = False
                    i += 1
                    continue
                if in_block_comment:
                    if ch == "*" and nxt == "/":
                        in_block_comment = False
                        i += 2
                        continue
                    i += 1
                    continue
                if in_str:
                    if escaped:
                        escaped = False
                    elif ch == "\\":
                        escaped = True
                    elif ch == '"':
                        in_str = False
                    i += 1
                    continue
                if ch == "/" and nxt == "/":
                    in_line_comment = True
                    i += 2
                    continue
                if ch == "/" and nxt == "*":
                    in_block_comment = True
                    i += 2
                    continue
                if ch == '"':
                    in_str = True
                    i += 1
                    continue
                if ch == "{":
                    braces += 1
                elif ch == "}":
                    braces -= 1
                elif ch == "(":
                    parens += 1
                elif ch == ")":
                    parens -= 1
                self.assertGreaterEqual(braces, 0, f"Unbalanced closing brace in {swift.name}")
                self.assertGreaterEqual(parens, 0, f"Unbalanced closing paren in {swift.name}")
                i += 1
            self.assertEqual(braces, 0, f"Unclosed brace in {swift.name}")
            self.assertEqual(parens, 0, f"Unclosed paren in {swift.name}")

    def test_enterprise_commands_are_device_signed_and_grant_no_local_authority(self):
        core = IOS_ROOT / "Sources/AnpFuelCore"
        shell = IOS_ROOT / "Sources/AnpFuelShell"
        sync = (core / "EnterpriseDeviceSync.swift").read_text(encoding="utf-8")
        # Every device-plane command and read goes through SignedRequestTransport.
        self.assertEqual(sync.count("transport.signedRequest("), 1)
        self.assertIn('method: "POST", path: path, body: body, expectedOwnerScope: ownerScope, expectedSessionFamilyId: sessionFamilyId', sync)
        self.assertIn('body: body, ownerScope: ownerScope, sessionFamilyId: session.familyId', sync)
        for route in ("/sync/operations", "/sync/reference", "/sync/attachments", "devices/", '"check"', '"enroll"', '"contact"'):
            self.assertIn(route, sync)
        # The only unsigned request is the capability-bound content ingress of a saved receipt.
        self.assertEqual(sync.count("uploads.send("), 1)
        self.assertIn("/content/upload", sync)
        self.assertIn("EnterpriseAttachmentWire.capabilityHeader", sync)
        transport = (core / "SignedRequestTransport.swift").read_text(encoding="utf-8")
        self.assertIn("SignedRequestProfile.enterpriseErrorCode(from: data)", transport)

        # The cookie plane reads contexts, invitations and checklists; it never carries device proof.
        company = (core / "EnterpriseCompanyAccess.swift").read_text(encoding="utf-8")
        self.assertNotIn('forHTTPHeaderField: "Signature', company)
        self.assertIn('"/v1/org-access/session/login"', company)
        self.assertIn('"/v1/org-access/contexts/list"', company)
        self.assertIn('"/v1/org-access/invitations/"', company)
        self.assertIn("request.httpShouldHandleCookies = false", company)

        coordinator = (shell / "EnterpriseCoordinator.swift").read_text(encoding="utf-8")
        views = (shell / "EnterpriseHubViews.swift").read_text(encoding="utf-8")
        for text in (coordinator, views):
            self.assertNotIn("URLRequest", text)
            self.assertNotIn("URLSession", text)
        self.assertIn("sync.deliver(partition: current.partition", coordinator)
        self.assertIn("EnterpriseOperationBuilder.startTrip(", coordinator)
        self.assertIn("EnterpriseOperationBuilder.submitExpense(", coordinator)

        # No locally minted authorization code, voucher or sample company.
        enterprise_sources = sorted(core.glob("Enterprise*.swift")) + sorted(shell.glob("Enterprise*.swift"))
        self.assertGreaterEqual(len(enterprise_sources), 8)
        for path in enterprise_sources:
            text = path.read_text(encoding="utf-8")
            for token in (
                "fuelingAuthCode", "fueling-authorizations/issue", "redemptions/confirm",
                "voucherCode", "/vouchers/issue", "joinSampleEnterprise", "sampleCompany",
            ):
                self.assertNotIn(token, text, f"{token} in {path.name}")
            self.assertNotRegex(
                text, r"(?i)(?:mint|issue|create|generate)[_\s]*(?:fueling[_\s]*)?(?:authorization|voucher)",
                f"Field-side authorization issuance in {path.name}",
            )
            # Tracking stays off on iOS: no location API in company mode.
            for token in ("CLLocationManager", "requestAlwaysAuthorization", "startMonitoring", "CoreLocation"):
                self.assertNotIn(token, text, f"{token} in {path.name}")
        self.assertRegex(views, r'Text\(\s*String\(localized:\s*"enterprise\.tracking_off"')
        tracking = (shell / "EnterpriseTrackingView.swift").read_text(encoding="utf-8")
        self.assertIn('Text(String(localized: "enterprise.tracking_off"))', tracking)
        self.assertIn('EnterpriseTrackingView(enterprise:', views)
        self.assertIn('EnterpriseTrackingView(enterprise:', (shell / "EnterpriseTripViews.swift").read_text(encoding="utf-8"))
        self.assertIn('enterprise.readTrackingPolicy(for: company)', tracking)
        self.assertIn('/tracking/policy/mine', company)

        state = (shell / "AppStateViewModel.swift").read_text(encoding="utf-8")
        self.assertNotIn("joinSampleEnterprise", state)
        self.assertNotIn("fuelingAuthCode", state)
        logout = state.split("public func logout()", 1)[1].split("public func deleteAccountAndPurge", 1)[0]
        self.assertIn("enterprise.purgeOwnedData()", logout)
        deletion = state.split("private func finishAccountDeletion", 1)[1].split("public func exportMyDataJson", 1)[0]
        self.assertIn("enterprise.purgeOwnedData()", deletion)
        environment = state.split("public func setApiEnvironment", 1)[1].split("public func togglePriceDropAlert", 1)[0]
        self.assertIn("enterprise.purgeOwnedData()", environment)

        # The hub is the real flow, wired to the coordinator; the placeholder is gone.
        profile = "".join(
            (shell / name).read_text(encoding="utf-8") for name in ("ProfileHomeView.swift", "ProfileTabViews.swift")
        )
        self.assertNotIn("struct EnterpriseHubSheetView", profile)
        # As on Android: an invitation is always reachable; company mode stays closed without a company.
        self.assertRegex(
            profile,
            r'tool\("business_outlined", String\(localized: "android\.enterprise_invitation_entry"\), \.enterpriseHub\)',
        )
        self.assertIn("let linked = signedIn && enterprise.entry.isOpen", profile)
        # The remembered link never outlives the company data, and a whole list from the server replaces it.
        entry = (core / "EnterpriseEntry.swift").read_text(encoding="utf-8")
        self.assertIn("guard signedIn else { return false }", entry)
        self.assertIn("return hasSelection || (linkToRecord ?? (remembered == true))", entry)
        coordinator = (shell / "EnterpriseCoordinator.swift").read_text(encoding="utf-8")
        self.assertIn("signedIn: accountId != nil, hasSelection: active != nil", coordinator)
        self.assertIn("listedCompanies: contextsLoaded ? contexts.count + suspendedCompanies.count : nil", coordinator)
        purge = coordinator.split("public func purgeOwnedData()", 1)[1].split("// MARK: - Contexts", 1)[0]
        self.assertIn("entryHints.forget()", purge)
        self.assertRegex(
            profile,
            r'AbIcon\(linked \? "chevron_right" : "lock"[\s\S]*?\.disabled\(!linked\)\s*'
            r'\.accessibilityHint\(linked \? "" : String\(localized: "android\.enterprise_context_entry_locked"\)\)',
        )
        self.assertIn("public struct EnterpriseHubSheetView: View", views)
        self.assertIn("enterprise: viewModel.enterprise", views)
        self.assertNotIn("ContentUnavailableView", views)
        app = (shell / "AnpFuelApp.swift").read_text(encoding="utf-8")
        self.assertIn("EnterpriseHubSheetView(viewModel: viewModel)", app)

        # Protected queue: per-partition files, backup-excluded and file-protected, purged by account.
        queue = (core / "EnterpriseQueue.swift").read_text(encoding="utf-8")
        self.assertIn("values.isExcludedFromBackup = true", queue)
        self.assertIn(".completeFileProtectionUntilFirstUserAuthentication", queue)
        self.assertIn("func purgeAccounts(except accountId: String)", queue)
        self.assertIn("public static let maxAttempts = 25", queue)

    def test_enterprise_xctest_vectors_match_the_shared_contracts(self):
        tests = IOS_ROOT / "Tests/AnpFuelCoreTests"
        fixtures = ROOT / "contracts/testdata/enterprise"

        def rows(relative):
            lines = (fixtures / relative).read_text(encoding="utf-8").splitlines()
            return {line.split("|")[0]: line.split("|") for line in lines[1:]}

        canonical = rows("sync/canonical-v1.psv")
        source = (tests / "EnterpriseCanonicalJsonTests.swift").read_text(encoding="utf-8")
        copied = re.findall(
            r'CanonicalVector\(id: "([^"]+)", rawHex: "([0-9a-f]*)", canonicalHex: (nil|"[0-9a-f]*"), failure: (nil|\.[a-z]+)\)',
            source,
        )
        self.assertGreaterEqual(len(copied), 20)
        for vector_id, raw, expected, failure in copied:
            row = canonical[vector_id]
            self.assertIn("raw_hex=" + raw, row[2].split(";"), vector_id)
            if expected == "nil":
                self.assertEqual(row[3], "error=" + failure[1:].upper(), vector_id)
            else:
                self.assertTrue(row[3].startswith("canonical_hex=" + expected.strip('"') + ";"), vector_id)

        operations = {}
        for relative in ("trip/trip-operations-v3.psv", "expense/expense-submit-v1.psv", "checklist/run-v1.psv"):
            operations.update(rows(relative))
        source = (tests / "EnterpriseOperationTests.swift").read_text(encoding="utf-8")
        copied = re.findall(r'static let ([a-z0-9_]+) = #"(.*)"#', source)
        self.assertGreaterEqual(len(copied), 9)
        for name, text in copied:
            row = operations[name.replace("_", "-")]
            self.assertEqual(row[3], "OK", name)
            self.assertEqual(bytes.fromhex(row[4]).decode("utf-8"), text, name)

        acks = {k: v for k, v in rows("sync/operations-v1.psv").items() if v[1] == "ACK"}
        copied = re.findall(r'AckVector\(id: "([^"]+)", expected: "([A-Z_]+)", raw: #"(.*)"#\)', source)
        self.assertEqual(len(copied), len(acks))
        for vector_id, expected, raw in copied:
            row = acks[vector_id]
            self.assertEqual(bytes.fromhex(row[2].split("raw_hex=", 1)[1].split(";", 1)[0]).decode("utf-8"), raw, vector_id)
            outcome = row[3].split(";")[1].split("=")[1] if row[3].startswith("final") else row[3].split("=")[1]
            self.assertEqual(outcome, expected, vector_id)

        reference = rows("sync/reference-feed-v1.psv")
        attachment = rows("sync/attachment-session-v1.psv")
        source = (tests / "EnterpriseAccessWireTests.swift").read_text(encoding="utf-8")
        copied = dict(re.findall(r'static let ([a-z0-9_]+) = #"(.*)"#', source))
        self.assertEqual(bytes.fromhex(reference["request-no-cursor"][5]).decode(), copied.pop("request_no_cursor"))
        self.assertEqual(bytes.fromhex(reference["request-with-cursor"][5]).decode(), copied.pop("request_with_cursor"))
        self.assertEqual(bytes.fromhex(attachment["request-meter-reading"][5]).decode(), copied.pop("request_meter_reading"))
        self.assertGreaterEqual(len(copied), 10)
        for name, text in copied.items():
            row = reference.get(name.replace("_", "-")) or attachment[name.replace("_", "-")]
            self.assertEqual(bytes.fromhex(row[2]).decode("utf-8"), text, name)

    def test_interface_test_data_exists_only_in_debug_simulator_builds(self):
        project = (IOS_ROOT / "AnpFuel.xcodeproj/project.pbxproj").read_text(encoding="utf-8")
        flag = "SWIFT_ACTIVE_COMPILATION_CONDITIONS = DEBUG;"
        self.assertEqual(project.count("SWIFT_ACTIVE_COMPILATION_CONDITIONS"), 1)
        self.assertIn("name = Debug;", project.split(flag, 1)[1].split("};", 2)[1])
        guard = "#if DEBUG && targetEnvironment(simulator)\n"
        for name in ("InterfaceTestData", "InterfaceTestCompany", "InterfaceTestAccount"):
            data = (IOS_ROOT / f"Sources/AnpFuelCore/{name}.swift").read_text(encoding="utf-8")
            self.assertTrue(data.startswith(guard), name)
            self.assertTrue(data.rstrip().endswith("#endif"), name)
        # Elsewhere the invented data is reached only between the same guard and its end.
        for path in (IOS_ROOT / "Sources").rglob("*.swift"):
            if path.name.startswith("InterfaceTest"):
                continue
            depth = 0
            for number, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
                text = line.strip()
                if text == guard.strip():
                    depth = 1
                elif depth and text.startswith("#if"):
                    depth += 1
                elif depth and text.startswith("#endif"):
                    depth -= 1
                elif text.startswith("#else") and depth == 1:
                    depth = 0
                if "InterfaceTest" in text:
                    self.assertTrue(depth, f"{path.name}:{number}")

    def test_developer_controls_are_absent_from_released_builds(self):
        # Another server also deletes the private data of this device, and Android offers neither control.
        controls = dict.fromkeys(("settings.network_server", "setApiEnvironment(", "$viewModel.isOfflineSimulation"), 0)
        for path in (IOS_ROOT / "Sources/AnpFuelShell").rglob("*.swift"):
            debug = []
            for number, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
                text = line.strip()
                if text.startswith("#if"):
                    debug.append(text == "#if DEBUG")
                elif text.startswith("#else") and debug:
                    debug[-1] = False
                elif text.startswith("#endif"):
                    debug.pop()
                for name in controls:
                    if name in text and "func " not in text:
                        controls[name] += 1
                        self.assertTrue(any(debug), f"{path.name}:{number}")
        self.assertTrue(all(controls.values()), controls)

    def test_every_contract_example_a_core_test_names_is_in_the_test_bundle(self):
        # On Linux the tests read the examples by path; on a Mac only the bundle has them.
        examples = {}
        for path in (ROOT / "contracts/testdata").rglob("*"):
            # The cases of the proofs have the names of models; no Swift test reads them yet.
            if path.suffix in {".json", ".psv"} and "lean" not in path.relative_to(ROOT).parts:
                examples.setdefault(path.stem, []).append("../" + path.relative_to(ROOT).as_posix())
        project = (ROOT / "iosApp/project.yml").read_text(encoding="utf-8")
        missing = set()
        for source in (ROOT / "iosApp/Tests/AnpFuelCoreTests").glob("*.swift"):
            text = source.read_text(encoding="utf-8")
            if "Bundle(for:" in text:
                for name in set(re.findall(r'"([a-z0-9]+(?:-[a-z0-9]+)+)"', text)) & examples.keys():
                    if not any(f"- path: {path}\n" in project for path in examples[name]):
                        missing.add(f"{source.name}: {name}")
        self.assertEqual(sorted(missing), [])

    def test_ledger_uses_a_selected_vehicle_exact_rules_and_real_sync_routes(self):
        shell = IOS_ROOT / "Sources/AnpFuelShell"
        core = IOS_ROOT / "Sources/AnpFuelCore"
        profile = (shell / "ProfileTabViews.swift").read_text(encoding="utf-8")
        views = (shell / "LedgerViews.swift").read_text(encoding="utf-8")
        self.assertNotIn("public struct VehiclesAndLedgerSheetView", profile)
        self.assertEqual(views.count("public struct VehiclesAndLedgerSheetView: View {"), 1)
        editor = views.split("struct LedgerEntryEditorView: View {", 1)[1].split("struct LedgerIndicatorsSection", 1)[0]
        self.assertIn("selection: $ledgerVehicleId", editor)
        self.assertRegex(
            editor,
            r'Text\(\s*String\(localized:\s*"ledger\.select_vehicle"[^\n]*\)\)\s*\.tag\(nil as String\?\)',
        )
        # A new entry has no vehicle unless the driver hub or one vehicle's records pass theirs.
        self.assertIn("self._ledgerVehicleId = State(initialValue: existing?.vehicleId ?? vehicleId)", editor)
        self.assertIn("vehicleId: String? = nil", editor)
        records = views.split("private struct VehicleRecordsView: View {", 1)[1].split("private struct AllLedgerRecordsView", 1)[0]
        self.assertEqual(records.count("existing: nil, vehicleId: vehicle.id"), 1)
        self.assertEqual(views.count("existing: nil, vehicleId:"), 1)
        hub = profile.split("public struct DriverHubSheetView: View {", 1)[1].split("private struct DriverAccessCard", 1)[0]
        self.assertIn("vehicles.count == 1 ? vehicles.first : vehicles.first { $0.id == chosenVehicleId }", hub)
        self.assertEqual(hub.count("existing: nil, vehicleId: vehicle.id"), 2)
        self.assertIn("EntryFormActions(isDisabled: ledgerVehicleId == nil, save: save, cancel: { dismiss() })", editor)
        self.assertNotIn('?? "default"', views)
        # Indicators come only from the exact Core port of Android MonthlyIndicators; the former
        # "unavailable" placeholder is gone and every unknown result keeps its reason.
        self.assertNotIn("PremiumEnergyCalculator.IntervalInput", views)
        self.assertNotIn("Indisponíveis enquanto o diário", views)
        self.assertIn("ledger.indicators(vehicle: vehicle, year: year, month: month)", views)
        self.assertIn("LedgerCoordinator.reasonLabel(reason)", views)
        coordinator = (shell / "LedgerCoordinator.swift").read_text(encoding="utf-8")
        self.assertIn("try LedgerIndicators.monthly(", coordinator)
        # An entry is saved, changed or deleted only by a write that reports its failure.
        entries = coordinator.split("// MARK: - Entries", 1)[1]
        self.assertNotIn("host.persist()", entries)
        self.assertNotIn("host.snapshot.ledgerEntries =", entries)
        self.assertIn("if let existing, !ledger.delete(existing) {", editor)
        form = (core / "LedgerEntryForm.swift").read_text(encoding="utf-8")
        self.assertIn("guard let vehicleId, let vehicle = vehicles.first(where: { $0.id == vehicleId }) else {", form)
        self.assertNotIn("Double(", form)
        indicators = (core / "LedgerIndicators.swift").read_text(encoding="utf-8")
        for reason in ("odometer-unit-unverified", "no-records", "phev-shared-distance", "odometer-missing",
                       "declared-fill-gap", "odometer-segment-boundary"):
            self.assertIn(f'"{reason}"', indicators)

        state = (shell / "AppStateViewModel.swift").read_text(encoding="utf-8")
        vehicle = state.split("func addVehicle(", 1)[1].split("func removeVehicle", 1)[0]
        editor = (core / "VehicleEditing.swift").read_text(encoding="utf-8")
        self.assertIn("draft.build(existing:", vehicle)
        self.assertIn("PortableMoney.parseBatteryCapacityWh", editor)
        self.assertNotIn("Double(batteryKwh", vehicle + editor)
        self.assertIn("ledger.admissionForNewVehicle()", vehicle)
        self.assertNotIn("VehicleRecord.maxFreeVehicles", vehicle)
        self.assertNotIn("func addLedgerEntry(", state)
        self.assertEqual(state.count("ledger.purgeOwnedData(accountId: ownerId)"), 2)

        client = (core / "LedgerSyncClient.swift").read_text(encoding="utf-8")
        backend = (ROOT / "backend/internal/modules/ledger/adapters/http/http.go").read_text(encoding="utf-8")
        for route in ("/v1/ledger/commands", "/v1/ledger/records", "/v1/ledger/consent", "/v1/ledger/erase"):
            self.assertIn(f'"{route}"', client)
            self.assertIn(f'r.Post("{route}"', backend)
        for path in ("commandsPath", "consentPath", "erasePath"):
            self.assertIn(f'transport.signedRequest(method: "POST", path: LedgerSyncWire.{path}', client)
        self.assertIn("transport.plainPost(path: LedgerSyncWire.recordsPath", client)
        self.assertIn("guard session.accountId == accountId else { throw LedgerSyncError.ownerMismatch }", client)

        tests = (IOS_ROOT / "Tests/AnpFuelCoreTests/LedgerSyncTests.swift").read_text(encoding="utf-8")
        api = ROOT / "contracts/testdata/api"
        commands = json.loads((api / "ledger-commands-valid.json").read_text(encoding="utf-8"))
        self.assertTrue(commands["valid"])
        value = commands["value"]
        self.assertIn(f'familyId: "{value["family_id"]}"', tests)
        self.assertIn(f'accessToken: "{value["access_token"]}"', tests)
        self.assertIn(f'operationId: "{value["commands"][0]["operation_id"]}"', tests)
        self.assertIn(f'"{value["commands"][0]["id"]}"', tests)
        page = json.loads((api / "ledger-page-valid.json").read_text(encoding="utf-8"))["value"]
        self.assertIn(f'dataset: .{page["dataset"]}, vehicleId: nil, limit: {page["limit"]}, cursor: nil', tests)
        consent = json.loads((api / "ledger-consent-valid.json").read_text(encoding="utf-8"))["value"]
        self.assertIn(f'datasets: [.{consent["datasets"][0]}], enabled: true', tests)
        erase = json.loads((api / "ledger-erase-valid.json").read_text(encoding="utf-8"))["value"]
        self.assertEqual(set(erase), {"family_id", "access_token"})
        self.assertIn('Set(erase.keys), ["family_id", "access_token"]', tests)
        invalid = json.loads((api / "ledger-consent-invalid.json").read_text(encoding="utf-8"))["value"]
        self.assertIn('\\"datasets\\":[\\"' + invalid["datasets"][0] + '\\"]', tests)

    def test_ledger_tests_replay_the_shared_premium_corpora_verbatim(self):
        fixtures = (IOS_ROOT / "Tests/AnpFuelCoreTests/LedgerFixtures.swift").read_text(encoding="utf-8")
        premium = ROOT / "contracts/testdata/premium"
        expected_lines = {"financial-execution-v1.csv": 37, "energy-execution-v1.csv": 12, "financial-wire-v1.csv": 23}
        for name, count in expected_lines.items():
            lines = [line for line in (premium / name).read_text(encoding="utf-8").splitlines() if line]
            self.assertEqual(len(lines), count, name)
            for line in lines:
                self.assertIn("        " + line + "\n", fixtures, f"{name}: {line}")
        registration = json.loads((premium / "vehicle-registration-v2.json").read_text(encoding="utf-8"))
        self.assertEqual(registration["version"], 2)
        self.assertEqual(fixtures.count("RegistrationCase(id: "), len(registration["cases"]))
        for case in registration["cases"]:
            self.assertIn(
                f'RegistrationCase(id: "{case["id"]}", registeredBefore: {case["registered_before"]}, '
                f'newDistinctIds: {case["new_distinct_ids"]}, scope: "{case["scope"]}", '
                f'authority: "{case["authority"]}", outcome: "{case["outcome"]}", '
                f'registeredAfter: {case["registered_after"]})',
                fixtures,
            )
        tests = IOS_ROOT / "Tests/AnpFuelCoreTests"
        math = (tests / "LedgerMathTests.swift").read_text(encoding="utf-8")
        self.assertIn("LedgerFixtures.financialExecution", math)
        self.assertIn("XCTAssertEqual(lines.count, 37)", math)
        self.assertIn("LedgerFixtures.energyExecution", math)
        self.assertIn("XCTAssertEqual(combinedRows, 2)", math)
        self.assertIn("LedgerFixtures.vehicleRegistration", math)
        models = (tests / "LedgerModelsTests.swift").read_text(encoding="utf-8")
        self.assertIn("LedgerFixtures.financialWire", models)

    def test_vehicle_photos_stay_local_and_purge_with_vehicle_and_owner(self):
        views = (IOS_ROOT / "Sources/AnpFuelShell/VehicleEditorViews.swift").read_text(encoding="utf-8")
        self.assertIn("PhotosPicker(", views)
        self.assertIn("VehicleLocalPhoto(sanitizing: bytes)", views)
        self.assertNotIn("URLSession", views)

        vehicle = (IOS_ROOT / "Sources/AnpFuelCore/VehicleEditing.swift").read_text(encoding="utf-8")
        self.assertIn("scope.storageKey", vehicle)
        self.assertIn("options.isExcludedFromBackup = true", vehicle)
        self.assertIn("data.write(to: file, options: [.atomic, .completeFileProtection])", vehicle)

        state = (IOS_ROOT / "Sources/AnpFuelShell/AppStateViewModel.swift").read_text(encoding="utf-8")
        # Logout and account deletion purge the departing owner; an origin switch every owner there.
        for function, call in (
            ("setApiEnvironment", "purgeVehiclePreferences(previousOrigin: snapshot.apiEnvironment.origin)"),
            ("logout", "purgeVehiclePreferences()"),
            ("finishAccountDeletion", "purgeVehiclePreferences()"),
        ):
            start = state.index(f"func {function}(")
            end = state.index("\n    }", start)
            self.assertIn(call, state[start:end], function)
        start = state.index("func purgeVehiclePreferences(")
        end = state.index("\n    }", start)
        self.assertIn("vehicleDetails.purge(scope: departing)", state[start:end])
        self.assertNotIn("vehicleDetails.purge()", state)
        start = state.index("func removeVehicles(")
        end = state.index("\n    }", start)
        self.assertIn("vehicleDetails.remove(id: id)", state[start:end])

    def test_manual_shift_uses_selected_vehicle_exact_money_and_clock(self):
        shell = IOS_ROOT / "Sources/AnpFuelShell"
        profile = (shell / "ProfileTabViews.swift").read_text(encoding="utf-8")
        driver = profile.split("public struct DriverHubSheetView: View {", 1)[1].split(
            "public struct SettingsSheetView", 1
        )[0]
        # The hub hands the chosen vehicle to the shift page, which never makes one up.
        self.assertIn("DriverWorkView(viewModel: viewModel, vehicleId: vehicle.id)", driver)
        work = "".join(
            (shell / name).read_text(encoding="utf-8")
            for name in ("DriverWorkViews.swift", "DriverWorkCards.swift", "DriverWorkModel.swift")
        )
        self.assertIn("model.start(vehicleId: vehicleId, odometer: startKm)", work)
        self.assertIn("host.startDriverShift(vehicleId: vehicleId, startOdometerKm: km)", work)
        log = (IOS_ROOT / "Sources/AnpFuelCore/DriverWorkLog.swift").read_text(encoding="utf-8")
        self.assertIn("LedgerUnits.parseScaled(", log)
        # Worked minutes come from the shift clock; lost time only counts after the driver's review.
        self.assertIn("minutes: closed.activeMinutes", work)
        for text in (driver, work, log):
            self.assertNotIn('"driver-vehicle"', text)
            self.assertNotIn("Double(", text)

        state = (shell / "AppStateViewModel.swift").read_text(encoding="utf-8")
        self.assertIn("startedAtLabel: Date().ISO8601Format()", state)
        self.assertIn("endedAtLabel: Date().ISO8601Format()", state)

    def test_driver_gps_uses_shared_location_and_only_persists_aggregate(self):
        shell = IOS_ROOT / "Sources/AnpFuelShell"
        state = (shell / "AppStateViewModel.swift").read_text(encoding="utf-8")
        self.assertIn("NavigationCoordinator(location: continuousLocation, store: savedMapStore)", state)
        self.assertIn("DriverGpsCoordinator(location: continuousLocation)", state)
        # Logout and account deletion purge the departing owner; an origin switch every owner there.
        for function, call in (
            ("setApiEnvironment", "purgeDriverGps(previousOrigin: snapshot.apiEnvironment.origin)"),
            ("logout", "purgeDriverGps()"),
            ("finishAccountDeletion", "purgeDriverGps()"),
        ):
            start = state.index(f"func {function}(")
            end = state.index("\n    }", start)
            self.assertIn(call, state[start:end], function)
        start = state.index("func purgeDriverGps(")
        end = state.index("\n    }", start)
        self.assertIn("driverGPS.purge(scope: driverGpsScope)", state[start:end])

        gps = (shell / "DriverGpsCoordinator.swift").read_text(encoding="utf-8")
        self.assertLess(gps.index("store.begin("), gps.index("location.start(consumer: .driver)"))
        self.assertIn("location.stop(consumer: .driver)", gps)
        self.assertNotIn("CLLocationManager", gps)
        self.assertNotIn("URLSession", gps)

        self.assertIn("TripRecordingCoordinator(location: continuousLocation, store: savedMapStore)", state)
        start = state.index("func purgeSavedAndEstimatedData(")
        end = state.index("\n    }", start)
        self.assertLess(state.index("tripRecording.stopCollecting()", start, end), state.index("savedMapStore.erase(", start, end))
        trip = (shell / "TripRecordingCoordinator.swift").read_text(encoding="utf-8")
        self.assertIn("location.start(consumer: .trip", trip)
        self.assertIn("location.stop(consumer: .trip)", trip)
        self.assertNotIn("CLLocationManager", trip)
        self.assertNotIn("URLSession", trip)

        journal = (IOS_ROOT / "Sources/AnpFuelCore/DriverGpsDistance.swift").read_text(encoding="utf-8")
        self.assertIn("scope.storageKey", journal)
        self.assertIn("exclusion.isExcludedFromBackup = true", journal)
        self.assertIn(".completeFileProtection", journal)
        for coordinate in ("latitude", "longitude", "CLLocation"):
            self.assertNotIn(coordinate, journal)

    def test_info_plist_privacy_manifest_and_entitlements_are_valid_and_safe(self):
        with (IOS_ROOT / "App/Info.plist").open("rb") as fh:
            info = plistlib.load(fh)
        self.assertEqual(info["CFBundleDisplayName"], "abastevo")
        self.assertEqual(info["CFBundleDevelopmentRegion"], "en")
        self.assertEqual(info["CFBundleShortVersionString"], "3.1.68")
        self.assertEqual(info["CFBundleVersion"], "30168")
        project = (IOS_ROOT / "AnpFuel.xcodeproj/project.pbxproj").read_text()
        spec = (IOS_ROOT / "project.yml").read_text()
        for key, field in [("MARKETING_VERSION", "CFBundleShortVersionString"), ("CURRENT_PROJECT_VERSION", "CFBundleVersion")]:
            self.assertIn(f'{key}: "{info[field]}"', spec)
            self.assertEqual(project.count(f"{key} = {info[field]};"), 2)
        self.assertIn("NSLocationWhenInUseUsageDescription", info)
        self.assertNotIn("NSLocationAlwaysUsageDescription", info)
        self.assertNotIn("NSLocationAlwaysAndWhenInUseUsageDescription", info)
        self.assertCountEqual(info["UIBackgroundModes"], ["location", "audio", "fetch"])
        self.assertEqual(info["BGTaskSchedulerPermittedIdentifiers"], ["com.anpfuel.app.personal-inbox"])
        self.assertIn("NSCameraUsageDescription", info)
        self.assertIn("NSPhotoLibraryUsageDescription", info)
        self.assertFalse(info["NSAppTransportSecurity"]["NSAllowsArbitraryLoads"])
        self.assertEqual(info["CFBundleURLTypes"][0]["CFBundleURLSchemes"], ["anpfuel"])
        self.assertEqual(len(info["CFBundleLocalizations"]), 8)

        with (IOS_ROOT / "App/PrivacyInfo.xcprivacy").open("rb") as fh:
            privacy = plistlib.load(fh)
        self.assertFalse(privacy["NSPrivacyTracking"])
        self.assertEqual(privacy["NSPrivacyTrackingDomains"], [])
        collected = privacy["NSPrivacyCollectedDataTypes"]
        names = {item["NSPrivacyCollectedDataType"] for item in collected}
        self.assertEqual(len(names), len(collected))
        self.assertEqual(names, {"NSPrivacyCollectedDataType" + field for field in [
            "Name", "EmailAddress", "UserID", "DeviceID", "CoarseLocation", "PhotosorVideos",
            "OtherUserContent", "CustomerSupport", "PurchaseHistory", "OtherFinancialInfo",
            "OtherUsageData",
        ]})
        for item in collected:
            self.assertIs(item["NSPrivacyCollectedDataTypeTracking"], False)
            self.assertIs(item["NSPrivacyCollectedDataTypeLinked"], True)
            self.assertEqual(item["NSPrivacyCollectedDataTypePurposes"],
                             ["NSPrivacyCollectedDataTypePurposeAppFunctionality"])
        reasons = {entry["NSPrivacyAccessedAPIType"]: entry["NSPrivacyAccessedAPITypeReasons"] for entry in privacy["NSPrivacyAccessedAPITypes"]}
        self.assertEqual(reasons["NSPrivacyAccessedAPICategoryUserDefaults"], ["CA92.1"])
        self.assertEqual(reasons["NSPrivacyAccessedAPICategoryFileTimestamp"], ["C617.1"])
        self.assertEqual(reasons["NSPrivacyAccessedAPICategoryDiskSpace"], ["E174.1"])

        with (IOS_ROOT / "App/AnpFuel.entitlements").open("rb") as fh:
            ent = plistlib.load(fh)
        self.assertEqual(ent["com.apple.developer.applesignin"], ["Default"])
        self.assertIn("applinks:abastevo.com.br", ent["com.apple.developer.associated-domains"])

    def test_map_uses_native_shared_selection_and_source_bound_pin(self):
        shell = IOS_ROOT / "Sources/AnpFuelShell"
        # The panels of the map live in their own file.
        surface = "\n".join((shell / name).read_text() for name in ["MapTabViews.swift", "MapStationPanels.swift"])
        self.assertIn("Map(position: $cameraPosition, selection: $selectedPin)", surface)
        self.assertNotIn(".sheet(item: $selectedEvPlace)", surface)
        self.assertIn("ChargingMapPanel(", surface)
        self.assertIn("StationMapPanel(", surface)
        self.assertIn("focusedPrice.source == source", surface)
        self.assertIn("focusedPrice.fuel == viewModel.snapshot.selectedFuel", surface)
        self.assertIn("focusedPrice.station == comparison?.id", surface)
        self.assertIn("android.map_sheet_anp_no_tariff", surface)
        self.assertIn("MapStationPrice.community(dossier.community[product], now: now)", surface)
        self.assertGreaterEqual(surface.count("StationPanelTabs("), 2)

    def test_navigation_and_action_icons_have_native_ios_symbols(self):
        icons = {asset.stem.removeprefix("ic_") for asset in (IOS_ROOT / "Assets.xcassets/Icons").glob("ic_*.imageset")}
        self.assertGreater(len(icons), 100)
        mapping = (IOS_ROOT / "Sources/AnpFuelCore/NativeSymbol.swift").read_text()
        names = re.findall(r'^        "([a-z_]+)": "[a-z0-9.]+",', mapping, re.M)
        self.assertCountEqual(names, icons)
        style = (IOS_ROOT / "Sources/AnpFuelShell/AbastevoStyle.swift").read_text()
        self.assertIn("NativeSymbol.actions[name]", style)
        self.assertIn("Image(systemName: symbol)", style)
        self.assertIn('Image(decorative: "ic_fuel_"', style)

    def test_xcode_project_references_every_swift_and_icon_asset(self):
        pbx = (IOS_ROOT / "AnpFuel.xcodeproj/project.pbxproj").read_text(encoding="utf-8")
        for folder in ["Sources/AnpFuelCore", "Sources/AnpFuelShell", "Tests/AnpFuelCoreTests"]:
            for swift in (IOS_ROOT / folder).glob("*.swift"):
                self.assertIn(swift.name, pbx, f"{swift.name} missing from project.pbxproj")
        # A renamed or deleted file that stays registered stops the Xcode build.
        present = {swift.name for swift in IOS_ROOT.rglob("*.swift")}
        self.assertEqual(set(re.findall(r"path = (\w+\.swift);", pbx)) - present, set())
        self.assertIn("ASSETCATALOG_COMPILER_APPICON_NAME = AppIcon;", pbx)
        self.assertIn("PRODUCT_BUNDLE_IDENTIFIER = com.anpfuel.app;", pbx)
        self.assertIn("PrivacyInfo.xcprivacy", pbx)
        self.assertIn("developmentRegion = en;", pbx)
        known_regions = re.search(r"knownRegions = \(([^)]+)\);", pbx)
        self.assertIsNotNone(known_regions)
        self.assertEqual(
            {name.strip().strip('"') for name in known_regions.group(1).split(",")},
            {"Base", "en", "pt-BR", "es", "de", "fr", "ja", "ru", "zh-Hans"},
        )
        self.assertEqual(re.findall(r"SWIFT_VERSION = ([^;]+);", pbx), ["5.0", "5.0"])
        self.assertIn('SWIFT_VERSION: "5.0"', (IOS_ROOT / "project.yml").read_text())
        self.assertIn("ENABLE_TESTABILITY = YES;", pbx)

        ET.parse(IOS_ROOT / "AnpFuel.xcodeproj/xcshareddata/xcschemes/AnpFuel.xcscheme")

        icon_catalog = json.loads((IOS_ROOT / "Assets.xcassets/AppIcon.appiconset/Contents.json").read_text(encoding="utf-8"))
        for entry in icon_catalog["images"]:
            self.assertTrue((IOS_ROOT / "Assets.xcassets/AppIcon.appiconset" / entry["filename"]).is_file(), entry["filename"])

    def test_xcode_project_registers_every_swift_source_and_catalog(self):
        import subprocess
        import sys

        result = subprocess.run(
            [sys.executable, str(ROOT / "scripts/ios_sync_xcodeproj.py"), "--check"],
            capture_output=True,
            text=True,
        )
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_training_terms_sha256_and_backend_origins_match_main(self):
        backend_terms = (ROOT / "backend/internal/platform/legalterms/text/training-consent-pt-BR.txt").read_bytes()
        expected_sha = hashlib.sha256(backend_terms).hexdigest()
        models_text = (IOS_ROOT / "Sources/AnpFuelCore/DomainModels.swift").read_text(encoding="utf-8")
        self.assertIn(expected_sha, models_text)
        self.assertIn("training-terms-v2", models_text)

        http_text = (IOS_ROOT / "Sources/AnpFuelCore/AbastevoBackendClient.swift").read_text(encoding="utf-8")
        self.assertIn("https://abastevo.com.br", http_text)
        self.assertIn("/v1/community/feed", http_text)
        canonical_text = models_text.split('public static let fullTextPtBr = """\n', 1)[1].split('\n"""', 1)[0]
        self.assertEqual(canonical_text.encode("utf-8") + b"\n", backend_terms)
        self.assertIn('Data((fullTextPtBr + "\\n").utf8)', models_text)

        views = (IOS_ROOT / "Sources/AnpFuelShell/TrainingConsentViews.swift").read_text(encoding="utf-8")
        self.assertIn("TrainingTermsContract.verifiedDigestMatches()", views)
        self.assertIn("android.privacy_training_unavailable", views)
        self.assertIn("android.privacy_rights_body", views)
        consent_wire = (IOS_ROOT / "Sources/AnpFuelCore/TrainingConsent.swift").read_text(encoding="utf-8")
        self.assertIn('statusPath = "/v1/privacy/training-consent"', consent_wire)
        self.assertIn("signedOwnerGet(", consent_wire)
        self.assertIn("requiresDeviceProof: true", consent_wire)
        for source in IOS_ROOT.glob("Sources/**/*Photo*.swift"):
            self.assertNotIn("TrainingConsent", source.read_text(encoding="utf-8"), source.name)

        energy_fixture = json.loads((ROOT / "contracts/testdata/premium/energy-v1.json").read_text(encoding="utf-8"))
        self.assertEqual(energy_fixture["cases"][0]["expected_wh_per_km"], "800/3")
        test_source = (IOS_ROOT / "Tests/AnpFuelCoreTests/DomainAndFeaturesTests.swift").read_text(encoding="utf-8")
        self.assertIn("for vector in intervals", test_source)
        pbx = (IOS_ROOT / "AnpFuel.xcodeproj/project.pbxproj").read_text(encoding="utf-8")
        self.assertIn("../contracts/testdata/premium/energy-v1.json", pbx)
        self.assertIn("energy-v1.json in Resources", pbx)

    def test_signed_transport_replays_the_backend_identity_vectors(self):
        tests = (IOS_ROOT / "Tests/AnpFuelCoreTests/SignedRequestTransportTests.swift").read_text(encoding="utf-8")
        vectors = {}
        for path in sorted((ROOT / "contracts/testdata/identity").glob("*.json")):
            vector = json.loads(path.read_text(encoding="utf-8"))
            vectors[vector["id"]] = vector
        for vector_id in ("auth-valid-register", "auth-valid-body"):
            vector = vectors[vector_id]
            self.assertTrue(vector["valid"])
            self.assertIn(vector["signature"], tests, vector_id)
            for line in vector["base_lines"]:
                self.assertIn(json.dumps(line), tests, vector_id)
        register = vectors["auth-valid-register"]
        for key in ("jwk_x", "jwk_y", "private_d"):
            self.assertIn(f'"{register[key]}"', tests)
        tampered = [vid for vid, v in vectors.items() if not v["valid"] and vid not in ("auth-expired", "auth-wrong-key", "auth-der-encoding")]
        self.assertGreaterEqual(len(tampered), 7)
        for vector_id in tampered:
            vector = vectors[vector_id]
            self.assertIn(f'id: "{vector_id}"', tests)
            self.assertIn(vector["signature"], tests, vector_id)
            for line in vector["base_lines"]:
                self.assertIn(json.dumps(line), tests, vector_id)
        self.assertIn(vectors["auth-der-encoding"]["signature"], tests)

        transport = (IOS_ROOT / "Sources/AnpFuelCore/SignedRequestTransport.swift").read_text(encoding="utf-8")
        backend = (ROOT / "backend/internal/modules/identity/adapters/auth/auth.go").read_text(encoding="utf-8")
        for header in ("Signature", "Signature-Created", "Signature-Expires", "Signature-Keyid", "Signature-Nonce"):
            self.assertIn(f'"{header}"', backend)
            self.assertIn(f'"{header}"', transport)
        proof = (IOS_ROOT / "Sources/AnpFuelCore/PortableAnonymousProof.swift").read_text(encoding="utf-8")
        self.assertIn("SHA512.hash(data: baseData)", proof)
        self.assertIn("SHA256.hash(data: Data(statement.utf8))", proof)
        self.assertIn("kSecAttrSynchronizable as String: false", (IOS_ROOT / "Sources/AnpFuelCore/DeviceIdentityFlow.swift").read_text(encoding="utf-8"))

    def test_identity_login_and_community_writes_use_real_routes(self):
        core = IOS_ROOT / "Sources/AnpFuelCore"
        identity = (core / "DeviceIdentityFlow.swift").read_text(encoding="utf-8")
        for route in ("/v1/identity/challenges", "/v1/contributors", "/v1/accounts/bindings/bind"):
            self.assertIn(f'"{route}"', identity)
        writes = (core / "CommunityWriteClient.swift").read_text(encoding="utf-8")
        for route in ("/v1/observations", "/v1/contributors/me/observations", "/v1/photo-captures", "/v1/uploads",
                      "/v1/feedback/comments", "/v1/forum/topics", "/v1/forum/posts/"):
            self.assertIn(f'"{route}', writes)
        self.assertIn('"region_uf"', writes)
        self.assertNotIn('"region":', writes)
        provider = (core / "AccountProviderLogin.swift").read_text(encoding="utf-8")
        self.assertIn('"/v1/accounts/providers/login"', provider)
        self.assertIn('"authorization_code"', provider)

        shell = IOS_ROOT / "Sources/AnpFuelShell"
        apple = (shell / "CommunityPublishingViews.swift").read_text(encoding="utf-8")
        self.assertIn("SignInWithAppleButton", apple)
        self.assertIn("request.requestedScopes = []", apple)
        self.assertIn("request.nonce = viewModel.prepareAppleSignInNonce()", apple)
        profile = (shell / "ProfileTabViews.swift").read_text(encoding="utf-8")
        self.assertIn("AppleSignInSection(viewModel: viewModel)", profile)
        self.assertNotIn("Indisponível nesta versão.", profile)

        state = (shell / "AppStateViewModel.swift").read_text(encoding="utf-8")
        auth = state.split("// MARK: - Auth & Account Management", 1)[1].split("// MARK: - Contributions and Photo Pipeline", 1)[0]
        for call in ("requestEmailCode", "consumeEmailCode", "createKeyAccount", "loginWithKey", "loginWithProvider", "logout()", "deleteAccount()"):
            self.assertNotIn(f"switch authFlow.{call}", auth)
        self.assertIn("AuthBlockingWork.run", auth)
        self.assertNotIn("savePriceContributionDraft", state)
        self.assertNotIn("saveStationCommentDraft", state)
        self.assertNotIn("saveForumTopicDraft", state)

    def test_savings_actions_fill_their_visible_touch_targets(self):
        shell = IOS_ROOT / "Sources/AnpFuelShell"
        view = (shell / "HomeSavingsCard.swift").read_text(encoding="utf-8")
        action = view.split("Button { detour = DetourOpening() }", 1)[1].split(".foregroundStyle(.white)", 1)[0]
        self.assertIn(".buttonStyle(.abastevoOutlinedOnHero)", action)
        design = (shell / "DesignSystem.swift").read_text(encoding="utf-8")
        self.assertIn("AbastevoButtonStyle(kind: .outlinedOnHero, wide: true)", design)
        self.assertIn(".frame(maxWidth: wide ? .infinity : nil, minHeight: 48)", design)
        self.assertIn(".contentShape(shape)", design)


    def test_active_drive_uses_only_admitted_positions_and_test_drive_is_simulator_only(self):
        shell = IOS_ROOT / "Sources/AnpFuelShell"
        drive = (shell / "ActiveDriveView.swift").read_text(encoding="utf-8")
        host = (shell / "NavigationCoordinator.swift").read_text(encoding="utf-8")
        root = (shell / "AnpFuelApp.swift").read_text(encoding="utf-8")
        self.assertIn("tracking.target(for: coordinator.liveFix)", drive)
        self.assertIn("camera.positionedByUser", drive)
        self.assertIn("liveFix = guidance?.liveFix", host)
        for token in ("CLLocationManager", "UserAnnotation(", ".userLocation(", "UserDefaults", "URLSession"):
            self.assertNotIn(token, drive)
        self.assertNotIn("currentPosition = fix.coordinate", host)
        for source, token in [(host, "func startInterfaceDrive"), (root, '"-AbastevoDriveControls"')]:
            before, after = source.split(token)
            self.assertIn("#if DEBUG && targetEnvironment(simulator)", before.rsplit("#endif", 1)[-1])
            self.assertIn("InterfaceTestData.isActive", before.rsplit("#if", 1)[-1] + after.split("#endif", 1)[0])
        self.assertNotIn("location.start", host.split("func startInterfaceDrive")[1].split("#endif", 1)[0])

    def test_ev_planner_keeps_the_private_preview_and_native_road_constraints(self):
        shell = IOS_ROOT / "Sources/AnpFuelShell"
        route = (shell / "RouteEditorViews.swift").read_text(encoding="utf-8")
        views = (shell / "EvCatalogViews.swift").read_text(encoding="utf-8")
        router = (shell / "EvCatalogModel.swift").read_text(encoding="utf-8")
        self.assertIn("if hasRoute { result }", route)
        self.assertIn("return coordinator.phase == .preview && ", route)
        self.assertIn("!target.staysInApp, let start = coordinator.origin", route)
        self.assertIn("waypoints: coordinator.stops", route)
        self.assertIn("roads: coordinator.roads", route)
        self.assertIn("selectedVehicle.chargeConnector", views)
        self.assertIn("points: [original.origin] + original.waypoints + [original.destination], roads: original.roads", views)
        self.assertIn(".onChange(of: app.currentSavedMapScope)", views)
        self.assertIn(".onChange(of: ev.snapshot?.sourceRevision)", views)
        self.assertIn("guard current(id) else { return }", views.split("await planner.plan", 1)[1].split("plan = result", 1)[0])
        self.assertNotIn("default: return code.rawValue", views)
        self.assertIn("directions.tollPreference = roads.avoidsTolls", router)
        self.assertIn("directions.highwayPreference = roads.avoidsMotorways", router)
        self.assertIn("guard points.count == 2", router)
        for marker in ["private struct InterfaceDriveRoads", "return InterfaceDriveRoads()"]:
            before = views.split(marker)[0].rsplit("#endif", 1)[-1]
            self.assertIn("#if DEBUG && targetEnvironment(simulator)", before)

    def test_map_routes_and_download_state_have_no_sample_data(self):
        shell = IOS_ROOT / "Sources/AnpFuelShell"
        page = (shell / "StationPageViews.swift").read_text(encoding="utf-8")
        maps = (shell / "MapTabViews.swift").read_text(encoding="utf-8")
        dossier = (IOS_ROOT / "Sources/AnpFuelCore/StationDossier.swift").read_text(encoding="utf-8")
        rules = (IOS_ROOT / "Sources/AnpFuelCore/StationScreenRules.swift").read_text(encoding="utf-8")
        # Only a verified position routes at once. An address goes through the place search, where the driver confirms the
        # match, and the coordinates of an unverified record are never read.
        self.assertIn("if pin(for: station) != nil { return .pin }", rules)
        self.assertNotIn("station.latitude", rules)
        self.assertIn("MapStationRoute.target(for: shown,", page)
        self.assertIn(".disabled(!hasRoute)", page)
        self.assertNotIn("shown.latitude", page)
        cover = page.split("struct StationRouteCover: View", 1)[1].split("// MARK:", 1)[0]
        self.assertIn("case .pin:\n            NativeRouteSheetView(viewModel: viewModel, station: station, home: home)", cover)
        self.assertIn("var home: HomeSelection? = nil", cover)
        self.assertIn("guard let point = result.coordinate else { return }", cover)
        self.assertNotIn("station.latitude", cover)
        self.assertIn("MapStationRoute.pin(for: station)", maps)
        self.assertIn("station.pinTier.allowsMapPin", dossier)
        view = (shell / "ActiveNavigationViews.swift").read_text(encoding="utf-8")
        guidance = (shell / "NavigationCoordinator.swift").read_text(encoding="utf-8")
        state = (shell / "AppStateViewModel.swift").read_text(encoding="utf-8")
        audio = (IOS_ROOT / "Sources/AnpFuelCore/IosPlatformServices.swift").read_text(encoding="utf-8")
        self.assertIn("await viewModel.requestRouteOrigin()", view)
        self.assertIn("MKDirections(request: request)", guidance)
        self.assertIn("try await directions.calculate()", guidance)
        self.assertIn("MKLaunchOptionsDirectionsModeDriving", view)
        self.assertIn("location.start {", guidance)
        self.assertIn("location.stop()", guidance)
        self.assertIn("NavigationGuidancePolicy.nativeLocaleFor", guidance)
        self.assertIn("AVSpeechSynthesizer()", audio)
        self.assertIn(".duckOthers", audio)
        self.assertGreaterEqual(state.count("navigation.stop()"), 3)
        offline = (shell / "OfflineNavigationViews.swift").read_text(encoding="utf-8")
        # B-BR-IOS-01: offline navigation hands off to Apple Maps offline maps;
        # the app never claims its own regional package is available.
        self.assertRegex(offline, r'Text\(\s*String\(localized:\s*"map\.offline\.unavailable"')
        self.assertRegex(offline, r'Label\(\s*String\(localized:\s*"map\.offline\.apple_maps"')
        self.assertIn("https://maps.apple.com/", offline)
        self.assertNotIn("FileManager", offline)
        store = (IOS_ROOT / "Sources/AnpFuelCore/IosLocalStore.swift").read_text(encoding="utf-8")
        self.assertNotIn("downloadedMapRegions", store)

    def test_garage_report_is_shared_from_memory_at_the_first_tap(self):
        source = (IOS_ROOT / "Sources/AnpFuelShell/LedgerMonthlyExportViews.swift").read_text(encoding="utf-8")
        garage = source.split("struct GarageMonthlyExport", 1)[1]
        self.assertIn(".sheet(item: $attachment)", garage)
        self.assertRegex(garage, r"guard valid\(result, at: Date\(\)\) else \{ return \}\s+attachment = result")
        self.assertIn("UIActivityItemsConfiguration(itemProviders:", garage)
        self.assertNotIn("ShareLink", garage)
        for disk in ("temporaryDirectory", "FileManager", ".write(to:"):
            self.assertNotIn(disk, source)

    def test_pages_over_other_pages_show_one_back_arrow(self):
        # The editor toolbar role adds an arrow to a covering page, which already brings its own.
        title_then_back = re.compile(
            r"\n( *)\.pageTitle\([^\n]*\n(?:\1 +[^\n]*\n|\1\)[^\n]*\n)*\1\.toolbar \{\n"
            r"\s*ToolbarItem\(placement: \.cancellationAction\) \{\s*(?:PageBackButton|Button)"
        )
        for source in sorted((IOS_ROOT / "Sources/AnpFuelShell").glob("*.swift")):
            with self.subTest(source=source.name):
                self.assertNotRegex(source.read_text(encoding="utf-8"), title_then_back)


if __name__ == "__main__":
    unittest.main(verbosity=2)
