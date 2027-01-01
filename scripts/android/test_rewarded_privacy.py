"""B-BR-ADS-08. Run the actual Java bridge with a synchronous, offline SDK double."""
from pathlib import Path
import subprocess
import tempfile
import unittest
import xml.etree.ElementTree as ET

ROOT = Path(__file__).resolve().parents[2]
BRIDGE = ROOT / "app/ads-admob/src/main/java/com/anpfuel/app/ads/AdMobRewardedBridge.java"
ADS = "com.google.android.gms.ads."
UMP = "com.google.android.ump."
REWARD = ADS + "rewarded."

# Only the documented, data-minimal API exists here. Passing user IDs,
# location, extras or targeting data to these builders cannot compile.
DOUBLES = {
    "android.content.Context": "class Context {}",
    "android.app.Activity": """class Activity extends android.content.Context {
      public boolean finished;
      public boolean isFinishing() { return finished; }
      public boolean isDestroyed() { return finished; }
      public android.content.Context getApplicationContext() { return this; }
    }""",
    "android.os.Looper": "class Looper { public static Looper getMainLooper() { return new Looper(); } }",
    "android.os.Handler": """class Handler {
      public static Runnable timeout;
      public Handler(Looper looper) {}
      public void postDelayed(Runnable r, long delay) { assert delay == 30000; timeout = r; }
      public void removeCallbacks(Runnable r) { if (r == timeout) timeout = null; }
    }""",
    UMP + "ConsentInformation": """class ConsentInformation {
      public enum PrivacyOptionsRequirementStatus { REQUIRED }
      public static boolean allowed;
      public PrivacyOptionsRequirementStatus getPrivacyOptionsRequirementStatus() {
        return PrivacyOptionsRequirementStatus.REQUIRED;
      }
      public boolean canRequestAds() { return allowed; }
      public void requestConsentInfoUpdate(android.app.Activity a, ConsentRequestParameters p,
          Runnable ok, java.util.function.Consumer<Object> failed) {
        Probe.events.add("update"); ok.run();
      }
    }""",
    UMP + "ConsentRequestParameters": """class ConsentRequestParameters {
      public static class Builder {
        public ConsentRequestParameters build() { return new ConsentRequestParameters(); }
      }
    }""",
    UMP + "UserMessagingPlatform": """class UserMessagingPlatform {
      public static ConsentInformation getConsentInformation(android.content.Context ctx) {
        Probe.events.add("ump"); return new ConsentInformation();
      }
      public static void loadAndShowConsentFormIfRequired(android.app.Activity a, java.util.function.Consumer<Object> callback) {
        Probe.events.add("form"); callback.accept(null);
      }
      public static void showPrivacyOptionsForm(android.app.Activity a, java.util.function.Consumer<Object> callback) {
        Probe.events.add("options"); callback.accept(null);
      }
    }""",
    ADS + "AdError": "class AdError {}",
    ADS + "LoadAdError": "class LoadAdError {}",
    ADS + "AdRequest": "class AdRequest { public static class Builder { public AdRequest build() {return new AdRequest();} } }",
    ADS + "FullScreenContentCallback": """abstract class FullScreenContentCallback {
      public abstract void onAdDismissedFullScreenContent();
      public abstract void onAdFailedToShowFullScreenContent(AdError error);
    }""",
    ADS + "RequestConfiguration": """class RequestConfiguration {
      public static final String MAX_AD_CONTENT_RATING_T = "T";
      public enum PublisherPrivacyPersonalizationState { DISABLED }
      public static class Builder {
        public Builder setMaxAdContentRating(String level) { Probe.events.add(level); return this; }
        public Builder setPublisherPrivacyPersonalizationState(PublisherPrivacyPersonalizationState p) {
          Probe.events.add(p.name()); return this;
        }
        public RequestConfiguration build() { return new RequestConfiguration(); }
      }
    }""",
    ADS + "MobileAds": """class MobileAds {
      public static void setRequestConfiguration(RequestConfiguration c) { Probe.events.add("configuration"); }
      public static void initialize(android.content.Context ctx, java.util.function.Consumer<Object> done) {
        Probe.events.add("initialize"); done.accept(null);
      }
    }""",
    REWARD + "ServerSideVerificationOptions": """class ServerSideVerificationOptions {
      public static class Builder {
        public Builder setCustomData(String data) { Probe.events.add(data); return this; }
        public ServerSideVerificationOptions build() { return new ServerSideVerificationOptions(); }
      }
    }""",
    REWARD + "RewardedAdLoadCallback": """abstract class RewardedAdLoadCallback {
      public abstract void onAdLoaded(RewardedAd ad);
      public abstract void onAdFailedToLoad(com.google.android.gms.ads.LoadAdError e);
    }""",
    REWARD + "RewardedAd": """class RewardedAd {
      public static RewardedAdLoadCallback pending;
      private com.google.android.gms.ads.FullScreenContentCallback callback;
      public static void load(android.app.Activity a, String unit, com.google.android.gms.ads.AdRequest req,
            RewardedAdLoadCallback done) { assert unit.equals("fixture"); Probe.events.add("load"); pending = done; }
      public void setFullScreenContentCallback(com.google.android.gms.ads.FullScreenContentCallback c) { callback = c; }
      public void setServerSideVerificationOptions(ServerSideVerificationOptions options) { Probe.events.add("ticket"); }
      public void show(android.app.Activity a, java.util.function.Consumer<Object> reward) {
        Probe.events.add("show"); reward.accept(null); callback.onAdDismissedFullScreenContent();
        callback.onAdFailedToShowFullScreenContent(null);
      }
    }""",
}

PROBE = """package fixture;
import android.app.Activity;
import com.anpfuel.app.ads.AdMobRewardedBridge;
import com.google.android.ump.ConsentInformation;
import com.google.android.gms.ads.rewarded.RewardedAd;
import java.util.*;

public final class Probe {
    public static final List<String> events = new ArrayList<>();
    static void expect(String... expected) {
        if (!events.equals(Arrays.asList(expected))) throw new AssertionError(events);
        events.clear();
    }
    public static void main(String[] args) {
        Activity host = new Activity();
        String ticket = "550e8400-e29b-41d4-a716-446655440000";
        var bridge = new AdMobRewardedBridge("fixture");
        var answers = new ArrayList<Integer>();
        assert !AdMobRewardedBridge.privacyOptionsRequired(host);
        AdMobRewardedBridge.showPrivacyOptions(host, () -> {});
        expect();
        bridge.show(host, ticket, answers::add);
        expect("ump", "update", "form");
        assert answers.remove(0) == AdMobRewardedBridge.UNAVAILABLE;
        ConsentInformation.allowed = true;
        bridge.show(host, ticket, answers::add);
        expect("ump", "update", "form", "T", "DISABLED", "configuration", "initialize", "load");
        RewardedAd.pending.onAdLoaded(new RewardedAd());
        expect(ticket, "ticket", "show");
        RewardedAd.pending.onAdLoaded(new RewardedAd());
        expect();
        assert answers.remove(0) == AdMobRewardedBridge.EARNED && answers.isEmpty();
        bridge.show(host, ticket, answers::add);
        expect("ump", "update", "form", "load");
        android.os.Handler.timeout.run();
        RewardedAd.pending.onAdLoaded(new RewardedAd());
        expect();
        assert answers.remove(0) == AdMobRewardedBridge.UNAVAILABLE && answers.isEmpty();
        bridge.show(host, ticket, answers::add);
        expect("ump", "update", "form", "load");
        ConsentInformation.allowed = false;
        RewardedAd.pending.onAdLoaded(new RewardedAd());
        expect();
        assert answers.remove(0) == AdMobRewardedBridge.UNAVAILABLE && answers.isEmpty();
        ConsentInformation.allowed = true;
        for (String malformed : new String[]{null, "", "person@example.invalid", ticket + ":account"}) {
            bridge.show(host, malformed, answers::add);
            expect();
            assert answers.remove(0) == AdMobRewardedBridge.UNAVAILABLE && answers.isEmpty();
        }
    }
}
"""


class AdConsentTest(unittest.TestCase):
    def test_no_sdk_auto_start_or_advertising_id(self):
        manifest = ET.parse(ROOT / "app/src/main/AndroidManifest.xml")
        name = "{http://schemas.android.com/apk/res/android}name"
        action = "{http://schemas.android.com/tools}node"
        for value in [ADS + "MobileAdsInitProvider", "com.google.android.gms.permission.AD_ID",
                      "android.permission.ACCESS_ADSERVICES_AD_ID"]:
            self.assertEqual([e.get(action) for e in manifest.iter() if e.get(name) == value], ["remove"])

    def test_request_and_verification_follow_consent(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            for name, body in DOUBLES.items():
                package, short = name.rsplit(".", 1)
                src = root / (short + ".java")
                src.write_text(f"package {package}; import fixture.Probe; public {body}")
            (root / "Probe.java").write_text(PROBE)
            subprocess.run(["javac", "-J-XX:ActiveProcessorCount=2", "--release", "17", "-d", root,
                            BRIDGE, *root.glob("*.java")], check=True, timeout=60)
            subprocess.run(["java", "-XX:ActiveProcessorCount=2", "-ea", "-cp", root, "fixture.Probe"],
                           check=True, timeout=30)
