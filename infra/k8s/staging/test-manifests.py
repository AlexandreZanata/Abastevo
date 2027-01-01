#!/usr/bin/env python3
"""Structural staging safety and render regressions; stdlib only."""
import json
from pathlib import Path
import subprocess
import tempfile
import textwrap
import unittest
import re
import os
import datetime
import signal
import time

ROOT = Path(__file__).resolve().parent

def obj(name):
    return json.loads((ROOT / name).read_text())

def obj_image(name):
    return re.search(r"^\s*image: (\S+)$",(ROOT / name).read_text(),re.M).group(1)

class StagingManifests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        # A throwaway pair: the job gets the public half, only "owner" can decrypt.
        keys=tempfile.TemporaryDirectory()
        cls.addClassCleanup(keys.cleanup)
        cls.owner=Path(keys.name)/"owner"
        cls.owner.mkdir(mode=0o700)
        cls.addClassCleanup(subprocess.run,["gpgconf","--homedir",str(cls.owner),"--kill","all"])
        gpg=["gpg","--batch","--quiet","--homedir",str(cls.owner)]
        subprocess.run([*gpg,"--passphrase","","--quick-gen-key","backup-test","default","default","never"],check=True,capture_output=True)
        cls.public_key=Path(keys.name)/"backup-public.asc"
        cls.public_key.write_bytes(subprocess.check_output([*gpg,"--armor","--export"]))

    def decrypted(self,path):
        return subprocess.run(["gpg","--batch","--quiet","--homedir",str(self.owner),"--decrypt",str(path)],check=True,capture_output=True).stdout

    def test_registry_render_requires_offline_source_root(self):
        path=ROOT/"registry-sync-cronjob.yaml"
        keys=set(re.findall(r"\$\{([A-Z0-9_]+)\}",path.read_text()))
        with tempfile.TemporaryDirectory() as directory:
            env=Path(directory)/"render.env"
            env.write_text("".join(k+"=/owned/fixture\n" for k in keys if k!="REGISTRY_RFB_SOURCE_PATH"))
            result=subprocess.run(["python3",str(ROOT/"render.py"),str(path)],env={**os.environ,"STAGING_RENDER_ENV":str(env)},text=True,capture_output=True)
            self.assertNotEqual(result.returncode,0)
            self.assertIn("REGISTRY_RFB_SOURCE_PATH",result.stderr)
            self.assertEqual(result.stdout,"")

    def test_database_liveness_survives_cpu_saturation(self):
        # A saturated 1-CPU database answered pg_isready after more than 1 s
        # and the old probe (1 s x 3) restarted it on 2026-11-28, turning a
        # load spike into an outage. Liveness only restarts a database that
        # stayed unresponsive for a minute; readiness keeps routing honest.
        text=(ROOT/"db-statefulset.yaml").read_text()
        def probe(name):
            block=text.split(name+":",1)[1].split("\n        name:",1)[0].split("readinessProbe:",1)[0]
            return {k:int(v) for k,v in re.findall(r"(failureThreshold|periodSeconds|timeoutSeconds): (\d+)",block)}
        live=probe("livenessProbe")
        self.assertGreaterEqual(live["timeoutSeconds"],5)
        self.assertGreaterEqual(live["failureThreshold"]*live["periodSeconds"],60)
        self.assertGreaterEqual(probe("readinessProbe")["timeoutSeconds"],3)

    def test_go_processes_match_cpu_limits(self):
        # GOMAXPROCS=2 under a 1-CPU limit was throttled ~6 s per 45 s of
        # saturation; matching the limit removed throttling and cut API CPU
        # per request by ~17% on 2026-11-28 (same load, two runs each).
        api = obj("api-deployment.yaml")["spec"]["template"]["spec"]["containers"]
        for container in api:
            env = {e["name"]: e.get("value") for e in container.get("env", [])}
            if "GOMAXPROCS" not in env:
                continue
            limit = container["resources"]["limits"]["cpu"]
            cores = float(limit[:-1]) / 1000 if limit.endswith("m") else float(limit)
            self.assertLessEqual(int(env["GOMAXPROCS"]), max(1, int(cores)), container["name"])

    def test_storage_is_independent_single_writer(self):
        api = obj("api-deployment.yaml")["spec"]["template"]["spec"]
        self.assertEqual({c["name"] for c in api["containers"]}, {"api", "worker"})
        self.assertNotIn("dev-private-media", {v["name"] for v in api["volumes"]})
        storage = obj("storage-deployment.yaml")
        self.assertEqual(storage["spec"]["replicas"], 1)
        self.assertEqual(storage["spec"]["strategy"], {"type": "Recreate"})
        self.assertEqual(storage["metadata"]["namespace"], "abastevo-temp")
        service = obj("storage-service.yaml")
        self.assertEqual(service["spec"]["type"], "ClusterIP")
        self.assertEqual(service["spec"]["selector"], storage["spec"]["selector"]["matchLabels"])
        self.assertEqual(service["spec"]["ports"][0]["port"], 9000)
        self.assertNotIn("nodePort", service["spec"]["ports"][0])
        env = {e["name"]:e.get("value") for e in api["containers"][0]["env"]}
        self.assertEqual(env["ANPFUEL_DEV_STORAGE_SERVICE"], "true")

    def test_private_bytes_reach_the_storage_without_the_edge(self):
        # The host edge takes 2 MB on the storage path, while a processed help
        # report recording has up to 20 MB (B-BR-HELP-03): API and worker
        # store and read it at the storage Service.
        service = obj("storage-service.yaml")
        direct = "http://%s:%d" % (service["metadata"]["name"], service["spec"]["ports"][0]["port"])
        for container in obj("api-deployment.yaml")["spec"]["template"]["spec"]["containers"]:
            env = {e["name"]: e.get("value") for e in container["env"]}
            self.assertEqual(env.get("ANPFUEL_R2_INTERNAL_ENDPOINT"), direct, container["name"])

    def test_reports_are_enabled_only_on_the_api(self):
        containers = obj("api-deployment.yaml")["spec"]["template"]["spec"]["containers"]
        # The worker keeps retention running even during a rollback.
        self.assertEqual([(c["name"], e.get("value")) for c in containers for e in c["env"]
                          if e["name"] == "ANPFUEL_HELPDESK_ENABLED"], [("api", "true")])

    def test_storage_answers_only_the_api_pod_and_the_copy_job(self):
        # The storage left the API pod's loopback for the cluster network that
        # neighbour projects share: only the API pod and the Job that copies the
        # files to another storage may open the S3 port.
        storage = obj("storage-deployment.yaml")["spec"]
        policy = obj("storage-networkpolicy.yaml")["spec"]
        self.assertEqual(policy["podSelector"], storage["selector"])
        self.assertEqual(policy["policyTypes"], ["Ingress"])
        copy = obj("jobs/storage-copy-job.yaml")["spec"]["template"]["metadata"]["labels"]
        self.assertEqual(copy, {"app": "abastevo-storage-copy"})
        self.assertEqual(policy["ingress"], [{
            "from": [{"podSelector": obj("api-deployment.yaml")["spec"]["selector"]}, {"podSelector": {"matchLabels": copy}}],
            "ports": [{"protocol": "TCP", "port": 9000}]}])
        pod = storage["template"]["spec"]
        self.assertFalse(pod["automountServiceAccountToken"])
        [container] = pod["containers"]
        self.assertEqual(container["securityContext"], {"allowPrivilegeEscalation": False, "capabilities": {"drop": ["ALL"]}})
        # No envFrom: the storage never sees the database or payment secrets.
        self.assertNotIn("envFrom", container)
        # Signatures carry the region, so the server must keep the live one.
        self.assertIn("MINIO_REGION_NAME", {e["name"] for e in container["env"]})

    EXTERNAL_STORAGE=["ANPFUEL_STORAGE_"+n for n in ("ENDPOINT","BUCKET","REGION","ACCESS_KEY_ID","SECRET_ACCESS_KEY")]

    def test_external_storage_is_off_without_its_secret(self):
        # B-BR-M07: a missing Secret leaves the five variables unset and the files
        # in the own storage. API and worker must use the same one.
        for container in obj("api-deployment.yaml")["spec"]["template"]["spec"]["containers"]:
            values=[e for e in container["env"] if e["name"].startswith("ANPFUEL_STORAGE_")]
            self.assertEqual(values,[{"name":n,"valueFrom":{"secretKeyRef":{"name":"abastevo-object-storage","key":n,"optional":True}}} for n in self.EXTERNAL_STORAGE],container["name"])

    def test_storage_copy_job_prepares_without_switching(self):
        # It reads another Secret than the Deployment: with one Secret, any restart
        # during the preparation would switch before the files were copied.
        job=obj("jobs/storage-copy-job.yaml")
        self.assertEqual((job["kind"],job["metadata"]),("Job",{"name":"abastevo-storage-copy","namespace":"abastevo-temp","labels":{"app":"abastevo-storage-copy"}}))
        spec=job["spec"]
        self.assertEqual(spec["backoffLimit"],0)
        self.assertLessEqual(spec["activeDeadlineSeconds"],3600)
        pod=spec["template"]["spec"]
        self.assertEqual(pod["restartPolicy"],"Never")
        self.assertFalse(pod["automountServiceAccountToken"])
        self.assertEqual(pod["securityContext"],{"runAsNonRoot":True,"runAsUser":65532,"runAsGroup":65532,"seccompProfile":{"type":"RuntimeDefault"}})
        # An interrupted check needs 20 s to remove its files.
        self.assertGreaterEqual(pod["terminationGracePeriodSeconds"],30)
        self.assertNotIn("volumes",pod)
        [container]=pod["containers"]
        self.assertEqual((container["image"],container["command"],container["args"]),("${API_IMAGE}",["/ops","storage"],["copy","--dry-run"]))
        self.assertEqual(container["securityContext"],{"allowPrivilegeEscalation":False,"capabilities":{"drop":["ALL"]},"readOnlyRootFilesystem":True})
        self.assertEqual(container["resources"]["limits"],{"cpu":"500m","memory":"512Mi"})
        # Eight files of 20 MiB at a time, with room for what was not collected yet.
        env={e["name"]:e for e in container["env"]}
        self.assertEqual((env.pop("GOMAXPROCS")["value"],env.pop("GOMEMLIMIT")["value"]),("1","384MiB"))
        # Two storages and nothing else: no database, payment or mail secret.
        self.assertNotIn("envFrom",container)
        [api]=[c for c in obj("api-deployment.yaml")["spec"]["template"]["spec"]["containers"] if c["name"]=="api"]
        [inside]=[e for e in api["env"] if e["name"]=="ANPFUEL_R2_INTERNAL_ENDPOINT"]
        self.assertEqual(env.pop("ANPFUEL_R2_INTERNAL_ENDPOINT"),inside)
        own={"ANPFUEL_R2_"+n:{"name":"abastevo-temp-secrets","key":"ANPFUEL_R2_"+n} for n in ("ENDPOINT","BUCKET","ACCESS_KEY_ID","SECRET_ACCESS_KEY")}
        own["ANPFUEL_R2_REGION"]={"name":"abastevo-temp-secrets","key":"ANPFUEL_R2_REGION","optional":True}
        candidate={n:{"name":"abastevo-object-storage-candidate","key":n} for n in self.EXTERNAL_STORAGE}
        self.assertEqual({n:e["valueFrom"]["secretKeyRef"] for n,e in env.items()},{**own,**candidate})

    def test_web_tier_keeps_the_capability_its_binary_needs(self):
        # The image gives /usr/bin/caddy a file capability, and Linux does not
        # run such a program in a container that lacks it, on any port.
        text=(ROOT/"web-deployment.yaml").read_text()
        block=text.split("        securityContext:\n",1)[1].split("        terminationMessagePath:",1)[0]
        lines=[line.strip() for line in block.splitlines() if not line.strip().startswith("#")]
        self.assertEqual(lines,["allowPrivilegeEscalation: false","capabilities:","add:","- NET_BIND_SERVICE","drop:","- ALL","readOnlyRootFilesystem: true"])

    def test_web_tier_drains_before_it_stops(self):
        # New connections reach the old pod until the node drops its route. One
        # refused connection sends the pages to the other server, which has none.
        text=(ROOT/"web-deployment.yaml").read_text()
        self.assertIn("        lifecycle:\n          preStop:\n            sleep:\n              seconds: 5\n",text)
        self.assertIn("      terminationGracePeriodSeconds: 30\n",text)

    def test_rollout_keeps_serving_replica(self):
        spec=obj("api-deployment.yaml")["spec"]
        self.assertEqual(spec["strategy"]["rollingUpdate"],{"maxSurge":1,"maxUnavailable":0})
        self.assertEqual(spec["minReadySeconds"],10)
        self.assertGreaterEqual(spec["revisionHistoryLimit"],3)
        pod=spec["template"]["spec"]
        self.assertGreater(pod["terminationGracePeriodSeconds"],30+10+5)
        api=pod["containers"][0]
        self.assertEqual(api["startupProbe"]["httpGet"]["path"],"/health/live")
        self.assertEqual(api["readinessProbe"]["periodSeconds"],3)
        # One replica: unready means that nobody answers. Six seconds of a slow
        # database made the pod unready and its answers became edge errors.
        self.assertEqual(api["readinessProbe"]["failureThreshold"],5)
        for container in pod["containers"]:
            self.assertEqual(container["imagePullPolicy"],"IfNotPresent")

    def test_market_only_api_receives_the_optional_checkout_secret(self):
        pod=obj("api-deployment.yaml")["spec"]["template"]["spec"]
        keys={"MODE","SALES","PRICE_ID","PORTAL_CONFIG_ID","SECRET_KEY","WEBHOOK_SECRET"}
        for container in pod["containers"]:
            values={e["name"]: e for e in container["env"] if e["name"].startswith("ANPFUEL_MARKET_PRO_")}
            self.assertEqual(set(values), {"ANPFUEL_MARKET_PRO_"+k for k in keys} if container["name"]=="api" else set())
            for k, entry in values.items():
                self.assertEqual(entry, {"name":k, "valueFrom":{"secretKeyRef":{
                    "name":"abastevo-market-pro", "key":k, "optional":True}}})

    def test_pauta_only_api_receives_the_optional_payment_link_secret(self):
        pod=obj("api-deployment.yaml")["spec"]["template"]["spec"]
        keys={"MODE","SALES","PRICE_ID","LINK_ID","LINK_URL","PORTAL_URL","WEBHOOK_SECRET"}
        for container in pod["containers"]:
            values={e["name"]: e for e in container["env"] if e["name"].startswith("ANPFUEL_PAUTA_")}
            self.assertEqual(set(values), {"ANPFUEL_PAUTA_"+k for k in keys} if container["name"]=="api" else set())
            for k, entry in values.items():
                self.assertEqual(entry, {"name":k, "valueFrom":{"secretKeyRef":{
                    "name":"abastevo-pauta", "key":k, "optional":True}}})

    def test_the_defence_is_off_without_its_secret_and_only_the_worker_holds_ai_keys(self):
        # A missing Secret leaves the variables unset, which means off. The API
        # answers the public, so it never receives a key of an AI provider.
        pod=obj("api-deployment.yaml")["spec"]["template"]["spec"]
        expected={
            "api":{n:"abastevo-defense" for n in ("ANPFUEL_DEFENSE_MODE","ANPFUEL_DEFENSE_POLICY","ANPFUEL_DEFENSE_EXEMPT")},
            "worker":{"ANPFUEL_DEFENSE_MODE":"abastevo-defense","ANPFUEL_MONITORING_WEBHOOK":"abastevo-monitoring",
                      **{n:"abastevo-defense-ai" for n in ("ANPFUEL_DEFENSE_AI_PROVIDERS","ANPFUEL_DEFENSE_AI_KEY","ANPFUEL_DEFENSE_AI_KEY_2")}}}
        for container in pod["containers"]:
            values={e["name"]:e for e in container["env"] if e["name"].startswith(("ANPFUEL_DEFENSE_","ANPFUEL_MONITORING_"))}
            self.assertEqual(set(values),set(expected[container["name"]]))
            for name,secret in expected[container["name"]].items():
                self.assertEqual(values[name],{"name":name,"valueFrom":{"secretKeyRef":{"name":secret,"key":name,"optional":True}}})

    def test_runtime_login_and_enterprise_switch(self):
        # EMP-REL-002 / EDR-366: both serving containers read the runtime DSN
        # key and the enterprise switch; schema work keeps the owner DSN.
        pod=obj("api-deployment.yaml")["spec"]["template"]["spec"]
        self.assertEqual({c["name"] for c in pod["containers"]},{"api","worker"})
        for container in pod["containers"]:
            names=[e["name"] for e in container["env"]]
            self.assertEqual(len(names),len(set(names)))
            env={e["name"]:e for e in container["env"]}
            database=env["ANPFUEL_DATABASE_URL"]
            self.assertNotIn("value",database)
            self.assertEqual(database["valueFrom"],{"secretKeyRef":{"name":"abastevo-temp-secrets","key":"ANPFUEL_RUNTIME_DATABASE_URL"}})
            self.assertEqual(env["ANPFUEL_ENTERPRISE_ENABLED"],{"name":"ANPFUEL_ENTERPRISE_ENABLED","value":"true"})
            self.assertEqual(container["envFrom"],[{"secretRef":{"name":"abastevo-temp-secrets"}}])
        agent=(ROOT.parent.parent/"deploy"/"agent"/"runtime"/"k8s.sh").read_text()
        self.assertNotIn("ANPFUEL_RUNTIME_DATABASE_URL",agent)
        # The Jobs need one value of the Secret, the owner DSN, and get no other.
        self.assertNotIn("envFrom:",agent)
        self.assertEqual(agent.count("secretKeyRef:"),3)
        self.assertEqual(agent.count("key: ANPFUEL_DATABASE_URL\n"),3)
        self.assertEqual(agent.count("\\$ANPFUEL_DATABASE_URL"),2)
        registry=(ROOT/"registry-sync-cronjob.yaml").read_text()
        self.assertIn("key: ANPFUEL_DATABASE_URL",registry)
        self.assertNotIn("ANPFUEL_RUNTIME_DATABASE_URL",registry)

    def test_serving_containers_hold_no_owner_credentials(self):
        # envFrom loads the whole Secret. An explicit empty value wins over it,
        # so a compromised API or worker never reads the database owner or the
        # storage root; both images run as uid 65532 and need no capability.
        pod=obj("api-deployment.yaml")["spec"]["template"]["spec"]
        self.assertFalse(pod["automountServiceAccountToken"])
        for container in pod["containers"]:
            env={e["name"]:e.get("value") for e in container["env"]}
            for name in ("DATABASE_USER","DATABASE_PASSWORD","DATABASE_NAME","MINIO_ROOT_USER","MINIO_ROOT_PASSWORD"):
                self.assertEqual(env[name],"",container["name"])
            self.assertEqual(container["securityContext"],{"allowPrivilegeEscalation":False,"capabilities":{"drop":["ALL"]},"runAsNonRoot":True})

    LIVE_ONLY_ONCE={
        "api":{"ANPFUEL_MAIL_MODE":"smtp","ANPFUEL_SMTP_HOST":"${SMTP_HOST}","ANPFUEL_SMTP_PORT":"587","ANPFUEL_SMTP_TLS":"starttls",
               "ANPFUEL_SMTP_PASSWORD_FILE":"/run/secrets/account-smtp/password"},
        "worker":{"ANPFUEL_ENTERPRISE_PORTAL_INDEXABLE":"true","ANPFUEL_ENTERPRISE_EXPORT_WINDOW_WEEKS":"12"}}
    BOTH={"ANPFUEL_FORUM_ENABLED":"true","ANPFUEL_STORE_ENVIRONMENT":"production","ANPFUEL_PLAY_PACKAGE_NAME":"com.abastevo",
          "ANPFUEL_PLAY_PRODUCTS":"abastevo_premium:monthly,yearly","ANPFUEL_PLAY_PUSH_SUBSCRIPTION":"${PLAY_PUSH_SUBSCRIPTION}",
          "ANPFUEL_PLAY_PUSH_AUDIENCE":"https://abastevo.com.br/v1/premium/provider-notifications",
          "ANPFUEL_PLAY_PUSH_SERVICE_ACCOUNT":"${PLAY_PUSH_SERVICE_ACCOUNT}"}

    def test_a_rebuild_keeps_forum_portal_payments_and_mail(self):
        # These settings were live only: a manifest without them would hide the
        # portal from search and switch off the forum, purchases and recovery mail.
        pod=obj("api-deployment.yaml")["spec"]["template"]["spec"]
        for container in pod["containers"]:
            env={e["name"]:e for e in container["env"]}
            for name,value in {**self.BOTH,**self.LIVE_ONLY_ONCE[container["name"]]}.items():
                self.assertEqual(env[name].get("value"),value,(container["name"],name))
            for name in ("ANPFUEL_STORE_TOKEN_KEY","ANPFUEL_STORE_BINDING_KEY"):
                self.assertEqual(env[name]["valueFrom"]["secretKeyRef"],{"name":"abastevo-play-billing","key":name})
            mounts={m["name"]:m for m in container["volumeMounts"]}
            files=[e["value"] for n,e in env.items() if n.endswith("_FILE")]
            for path in files:
                [mount]=[m for m in mounts.values() if path.startswith(m["mountPath"]+"/")]
                self.assertTrue(mount["readOnly"])
        api={e["name"]:e for e in pod["containers"][0]["env"]}
        for name,key in (("ANPFUEL_SMTP_USERNAME","username"),("ANPFUEL_SMTP_FROM","from"),("ANPFUEL_SMTP_FROM_NAME","name")):
            self.assertEqual(api[name]["valueFrom"]["secretKeyRef"],{"name":"abastevo-recovery-smtp","key":key})

    def test_manifests_hold_no_release_state_or_private_names(self):
        # The agent writes the revision; a stale copy here would replace it. The
        # repository is public: the mail host and cloud accounts are placeholders.
        text="".join(p.read_text() for p in [*ROOT.glob("*.yaml"),*ROOT.glob("jobs/*.yaml")])
        self.assertNotIn("source-revision",text)
        for private in ("gserviceaccount.com","projects/","smtp."):
            self.assertNotIn(private,text)

    def test_limit_range_matches_the_namespace(self):
        limits=obj("limitrange.yaml")
        self.assertEqual((limits["kind"],limits["metadata"]),("LimitRange",{"name":"abastevo-temp-limits","namespace":"abastevo-temp"}))
        self.assertEqual(limits["spec"]["limits"],[{"type":"Container","default":{"cpu":"500m","memory":"512Mi"},"defaultRequest":{"cpu":"100m","memory":"128Mi"}}])

    def test_database_answers_only_its_clients(self):
        # Every pod of the cluster could open 5432; the password was the only
        # control. Each client is found by the label that its template has.
        policy=obj("db-networkpolicy.yaml")
        self.assertEqual(policy["metadata"],{"name":"abastevo-temp-db","namespace":"abastevo-temp"})
        spec=policy["spec"]
        self.assertEqual(spec["podSelector"],{"matchLabels":{"app":"abastevo-temp-db"}})
        self.assertIn("      app: abastevo-temp-db\n",(ROOT/"db-statefulset.yaml").read_text())
        self.assertEqual(spec["policyTypes"],["Ingress"])
        [rule]=spec["ingress"]
        self.assertEqual(rule["ports"],[{"protocol":"TCP","port":5432}])
        self.assertTrue(all(set(peer)=={"podSelector"} for peer in rule["from"]))
        apps,agent=rule["from"]
        [allowed]=apps["podSelector"]["matchExpressions"]
        self.assertEqual((allowed["key"],allowed["operator"]),("app","In"))
        clients=set()
        for path in sorted(ROOT.glob("*.yaml")):
            if "ANPFUEL_DATABASE_URL" in path.read_text():
                template=path.read_text().split("template",1)[1] if path.name.startswith("registry") else ""
                if template:
                    clients.add(re.findall(r"labels:\n\s+app: (\S+)",template)[-1])
                else:
                    doc=obj(path.name)["spec"]
                    clients.add((doc["jobTemplate"]["spec"] if "jobTemplate" in doc else doc)["template"]["metadata"]["labels"]["app"])
        # The opt-in connector is rendered separately from the signed API receipt.
        clients.add("abastevo-temp-chat")
        # A manual registry run has no manifest; its guard demands this label.
        guard=(ROOT.parent.parent/"scripts"/"load"/"guard_job.py").read_text()
        clients.add(re.search(r'get\("app"\) != "([a-z-]+)"',guard).group(1))
        self.assertEqual(set(allowed["values"]),clients)
        self.assertEqual(agent["podSelector"]["matchLabels"],{"app.kubernetes.io/managed-by":"abastevo-deploy-agent"})
        jobs=(ROOT.parent.parent/"deploy"/"agent"/"runtime"/"k8s.sh").read_text().split("kind: Job")[1:]
        self.assertEqual(len(jobs),3)
        for job in jobs:
            self.assertIn("app.kubernetes.io/managed-by: abastevo-deploy-agent",job.split("  template:",1)[1].split("    spec:",1)[0])

    def test_every_pod_has_the_default_system_call_filter(self):
        runtime={"type":"RuntimeDefault"}
        for name in ("api-deployment.yaml","storage-deployment.yaml"):
            self.assertEqual(obj(name)["spec"]["template"]["spec"]["securityContext"]["seccompProfile"],runtime,name)
        for name in ("daily-backup-cronjob.yaml","monitoring-cronjob.yaml"):
            self.assertEqual(obj(name)["spec"]["jobTemplate"]["spec"]["template"]["spec"]["securityContext"]["seccompProfile"],runtime,name)
        for name in ("db-statefulset.yaml","web-deployment.yaml","registry-sync-cronjob.yaml"):
            self.assertRegex((ROOT/name).read_text(),r"seccompProfile:\n\s+type: RuntimeDefault\n",name)
        database=(ROOT/"db-statefulset.yaml").read_text()
        self.assertIn("      automountServiceAccountToken: false\n",database)
        self.assertIn("        securityContext:\n          allowPrivilegeEscalation: false\n",database)
        # Operator tools of October were mounted next to the serving processes.
        api=(ROOT/"api-deployment.yaml").read_text()
        self.assertNotIn("rst-compatible-binaries",api)
        self.assertNotIn("${RST_",api)

    def test_agent_jobs_are_confined(self):
        jobs=(ROOT.parent.parent/"deploy"/"agent"/"runtime"/"k8s.sh").read_text().split("kind: Job")[1:]
        for job in jobs:
            role=re.search(r"abastevo.com/role: (\w+)",job).group(1)
            pod=job.split("\nYAML",1)[0]+"\n"
            self.assertIn("      securityContext:\n        seccompProfile:\n          type: RuntimeDefault\n",pod,role)
            self.assertIn("            allowPrivilegeEscalation: false\n",pod,role)
            # Ends for certain inside the 15 s that the agent still waits.
            self.assertIn("      terminationGracePeriodSeconds: 10\n",pod,role)
            self.assertIn('              drop: ["ALL"]\n',pod,role)
            # The dump directory belongs to the agent's user with mode 700; root
            # without this one capability cannot write there.
            self.assertEqual('add: ["DAC_OVERRIDE"]' in pod,role=="backup",role)

    def test_public_reads_are_cached_and_bounded(self):
        [api]=[c for c in obj("api-deployment.yaml")["spec"]["template"]["spec"]["containers"] if c["name"]=="api"]
        env={e["name"]:e.get("value") for e in api["env"]}
        self.assertTrue(0<int(env["ANPFUEL_PUBLIC_CACHE_MB"])<=64)
        self.assertGreaterEqual(int(env["ANPFUEL_PUBLIC_READS_PER_SECOND"]),10)

    def test_contributor_pages_know_their_repository(self):
        # Without it every contributor list answers 503 (B-BR-CTB-01).
        [api]=[c for c in obj("api-deployment.yaml")["spec"]["template"]["spec"]["containers"] if c["name"]=="api"]
        env={e["name"]:e.get("value") for e in api["env"]}
        self.assertEqual(env.get("ANPFUEL_GITHUB_REPO"),"AlexandreZanata/Abastevo")

    def test_monitoring_cronjob_is_isolated_and_read_only(self):
        # The alert evaluator reads the database through its own read-only
        # login (infra/db/monitoring-role.sql) and a two-key secret; it never
        # sees the serving secret, the runtime or owner DSN, or the API.
        cron=obj("monitoring-cronjob.yaml")
        spec=cron["spec"]
        self.assertEqual(cron["metadata"]["namespace"],"abastevo-temp")
        self.assertEqual(spec["schedule"],"*/5 * * * *")
        self.assertEqual(spec["concurrencyPolicy"],"Forbid")
        self.assertLess(spec["startingDeadlineSeconds"],300)
        job=spec["jobTemplate"]["spec"]
        self.assertEqual(job["backoffLimit"],0)
        self.assertLess(job["activeDeadlineSeconds"],300)
        pod=job["template"]["spec"]
        self.assertFalse(pod["automountServiceAccountToken"])
        self.assertTrue(pod["securityContext"]["runAsNonRoot"])
        [container]=pod["containers"]
        self.assertEqual(container["command"][:3],["/ops","monitoring","eval"])
        state=container["command"][container["command"].index("--state")+1]
        self.assertEqual([m["mountPath"] for m in container["volumeMounts"]],["/state"])
        self.assertTrue(state.startswith("/state/"))
        self.assertNotIn("envFrom",container)
        refs={e["name"]:e["valueFrom"]["secretKeyRef"] for e in container["env"] if "valueFrom" in e}
        self.assertEqual(refs,{
            "ANPFUEL_DATABASE_URL":{"name":"abastevo-monitoring","key":"ANPFUEL_DATABASE_URL"},
            "ANPFUEL_MONITORING_WEBHOOK":{"name":"abastevo-monitoring","key":"ANPFUEL_MONITORING_WEBHOOK"},
        })
        self.assertTrue(container["securityContext"]["readOnlyRootFilesystem"])
        self.assertEqual(container["securityContext"]["capabilities"]["drop"],["ALL"])
        self.assertTrue(container["resources"]["limits"] and container["resources"]["requests"])
        role=(ROOT.parent.parent/"db"/"monitoring-role.sql").read_text()
        grants=re.findall(r"^GRANT (.+?) ON",role,re.M)
        self.assertEqual(grants,["USAGE","SELECT (id, kind, status, attempts, lease_token, created_at)","SELECT (job_id, lease_token)","SELECT (state, pilot, approved, requested_at)","SELECT (review_state, review_deadline)","SELECT (state, kind, declared_bytes, final_bytes, thumbnail_bytes, held_until)","SELECT (source, checked_on, state, reason, detail, checked_at)","SELECT (post_id, state, approved_revision, publish_at)","SELECT (id, revision)","SELECT (id, module, signal, level, detail, revision, opened_at, closed_at)","SELECT (module, signal, blind, looked_at)","EXECUTE"])
        # Counts only: the one function it may call, and no Fiscal table.
        self.assertEqual(role.count("ON FUNCTION public.fiscal_health() TO"),1)
        self.assertNotRegex(role,r"GRANT[^;]*(org_fiscal|fiscal_checkouts|fiscal_stripe)")
        self.assertIn("default_transaction_read_only = on",role)

    def test_daily_backup_cronjob_is_bounded_and_isolated(self):
        # Daily database + private media copies (operations/backup.md). The job
        # only reads the media and finishes before the 03:17 registry sync.
        cron=obj("daily-backup-cronjob.yaml")
        spec=cron["spec"]
        self.assertEqual((cron["metadata"]["namespace"],spec["schedule"],spec["timeZone"]),("abastevo-temp","37 2 * * *","America/Cuiaba"))
        self.assertEqual(spec["concurrencyPolicy"],"Forbid")
        job=spec["jobTemplate"]["spec"]
        self.assertEqual(job["backoffLimit"],0)
        self.assertLessEqual(job["activeDeadlineSeconds"],1800)
        pod=job["template"]["spec"]
        self.assertFalse(pod["automountServiceAccountToken"])
        [container]=pod["containers"]
        self.assertEqual(container["image"],obj_image("db-statefulset.yaml"))
        self.assertNotIn("envFrom",container)
        refs={e["name"]:e["valueFrom"]["secretKeyRef"] for e in container["env"] if "valueFrom" in e}
        self.assertEqual(refs,{"ANPFUEL_DATABASE_URL":{"name":"abastevo-temp-secrets","key":"ANPFUEL_DATABASE_URL"}})
        mounts={m["name"]:m for m in container["volumeMounts"]}
        self.assertTrue(mounts["media"].get("readOnly"))
        self.assertFalse(mounts["backup"].get("readOnly",False))
        volumes={v["name"]:v for v in pod["volumes"]}
        self.assertEqual(volumes["media"]["hostPath"]["path"],"${PRIVATE_MEDIA_PATH}")
        self.assertEqual(volumes["backup"]["hostPath"]["path"],"${BACKUP_DAILY_PATH}")
        # Optional, so that a missing key ends the job at once with its reason: a
        # required volume would only keep the pod waiting until the deadline.
        self.assertEqual(volumes["backup-key"]["configMap"],{"name":"abastevo-backup-key","optional":True})
        env={e["name"]:e.get("value") for e in container["env"]}
        self.assertEqual(env["BACKUP_KEY"],mounts["backup-key"]["mountPath"]+"/backup-public.asc")
        security=container["securityContext"]
        self.assertEqual((security["allowPrivilegeEscalation"],security["capabilities"]["drop"],security["readOnlyRootFilesystem"]),(False,["ALL"],True))
        self.assertTrue(container["resources"]["limits"] and container["resources"]["requests"])

    def daily_backup_script(self):
        return obj("daily-backup-cronjob.yaml")["spec"]["jobTemplate"]["spec"]["template"]["spec"]["containers"][0]["command"][2]

    def release_backup_job(self):
        # What the deploy agent sends to the cluster before a release.
        adapter=ROOT.parents[1]/"deploy"/"agent"/"runtime"/"k8s.sh"
        return subprocess.run(["bash","-c",f'. "{adapter}"; runtime_kubectl() {{ cat >&3; }}; runtime_wait_job() {{ :; }}; '
                               "runtime_backup ns job image secret /srv/dumps pre-test sha 60 3>&1"],check=True,text=True,capture_output=True).stdout

    def release_backup_script(self,backup,key):
        script=self.release_backup_job().split("            - |\n",1)[1].split("\n          volumeMounts:",1)[0]
        return textwrap.dedent(script).replace("/backup-key/backup-public.asc",str(key)).replace("/backup/",f"{backup}/")

    def start_backup(self,directory,job="daily",restore_code=0,media_files=("bucket/photo.jpg",),key=None,stubs=()):
        root=Path(directory)
        bin_,backup,media,tmp=root/"bin",root/"backup",root/"media",root/"tmp"
        for path in (bin_,backup,media,tmp):
            path.mkdir(exist_ok=True)
        for name in media_files:
            (media/name).parent.mkdir(parents=True,exist_ok=True)
            (media/name).write_text("private bytes "+name)
        for name,text in {"pg_dump":'printf "PGDMP fixture"',"pg_restore":f"grep -q PGDMP || exit 1\nexit {restore_code}",**dict(stubs)}.items():
            (bin_/name).write_text(f"#!/bin/sh\n{text}\n")
            (bin_/name).chmod(0o755)
        key=key or self.public_key
        script=self.daily_backup_script() if job=="daily" else self.release_backup_script(backup,key)
        env={**os.environ,"PATH":f"{bin_}:{os.environ['PATH']}","TMPDIR":str(tmp),"BACKUP_DIR":str(backup),"MEDIA_DIR":str(media),
             "BACKUP_KEY":str(key),"KEEP_DAILY":"7","KEEP_WEEKLY":"4","ANPFUEL_DATABASE_URL":"postgres://fixture.invalid/db"}
        return subprocess.Popen(["bash","-c",script],env=env,text=True,stdout=subprocess.PIPE,stderr=subprocess.PIPE,start_new_session=True),backup

    def run_backup(self,directory,**options):
        process,backup=self.start_backup(directory,**options)
        stdout,stderr=process.communicate(timeout=60)
        return subprocess.CompletedProcess(process.args,process.returncode,stdout,stderr),backup

    def media_listing(self,copy):
        return subprocess.run(["tar","-tf","-"],input=self.decrypted(copy/"media.tar.gpg"),check=True,capture_output=True).stdout.decode()

    def assert_nothing_readable(self,backup):
        for path in backup.rglob("*"):
            if path.is_file():
                self.assertIsNone(re.search(b"PGDMP|private bytes",path.read_bytes()),path.name)

    def seed_daily_copies(self,backup,days):
        today=datetime.datetime.now(datetime.timezone.utc).date()
        names=[]
        for age in days:
            name="daily-"+(today-datetime.timedelta(days=age)).strftime("%Y%m%d")+"T063700Z"
            (backup/name).mkdir(parents=True)
            (backup/name/"SHA256SUMS").write_text("seed\n")
            names.append((age,name))
        return names

    def test_backups_leave_out_the_data_of_short_lived_tables(self):
        # B-BR-EXP-05 and security-privacy.md: export documents, challenges, codes
        # and IP rate windows live hours at most, so no dump keeps them.
        # B-BR-FIS-042: a restored journal must never inherit authority to send.
        tables=("account_export_chunks","identity_challenges","identity_rate_windows","account_email_codes","helpdesk_web_codes","fiscal_journal_permits")
        infra=Path(__file__).resolve().parents[2]
        for name in ("k8s/staging/daily-backup-cronjob.yaml","scripts/backup.sh","deploy/agent/runtime/k8s.sh"):
            dumps=[line for line in (infra/name).read_text().replace("\\n","\n").splitlines()
                   if re.search(r"\bpg_dump\b.* -Fc",line)]
            self.assertTrue(dumps,name)
            for line in dumps:
                for table in tables:
                    self.assertIn(f"--exclude-table-data=public.{table} ",line,name)

    def test_daily_backup_verifies_then_keeps_7_daily_and_4_sundays(self):
        with tempfile.TemporaryDirectory() as directory:
            backup=Path(directory)/"backup"
            seeded=self.seed_daily_copies(backup,range(1,41))
            (backup/"operator-notes").mkdir()
            stale=backup/".partial-20261101T063700Z"
            stale.mkdir()
            os.utime(stale,(0,0))
            result,_=self.run_backup(directory)
            self.assertEqual(result.returncode,0,result.stderr)
            [new]=[p for p in backup.iterdir() if p.name.startswith("daily-") and p.name.endswith("Z") and (p/"db.dump.gpg").exists()]
            check=subprocess.run(["sha256sum","--check","--quiet","SHA256SUMS"],cwd=new,capture_output=True)
            self.assertEqual(check.returncode,0)
            self.assertIn("./bucket/photo.jpg",self.media_listing(new))
            expected,daily,weekly=set(),1,0
            for age,name in seeded:
                if age>35:
                    continue
                if daily<7:
                    daily+=1; expected.add(name); continue
                weekday=datetime.datetime.strptime(name[6:14],"%Y%m%d").isoweekday()
                if weekday==7 and weekly<4:
                    weekly+=1; expected.add(name)
            kept={p.name for p in backup.iterdir()}-{new.name}
            self.assertEqual(kept,expected|{"operator-notes"})
            self.assertEqual((daily,weekly),(7,4))  # 40 days hold at least four Sundays past the newest week

    def test_daily_backup_leaves_out_help_report_attachments(self):
        # B-BR-HELP-10: deleted after 30 days, so never kept in a 35-day copy.
        with tempfile.TemporaryDirectory() as directory:
            result,backup=self.run_backup(directory,media_files=(
                "bucket/driver-photos/photo.jpg","bucket/helpdesk/one.jpg/xl.meta","bucket/helpdesk-q/file/0/xl.meta"))
            self.assertEqual(result.returncode,0,result.stderr)
            [new]=[p for p in backup.iterdir() if p.name.startswith("daily-")]
            listing=self.media_listing(new)
            self.assertIn("./bucket/driver-photos/photo.jpg",listing)
            self.assertNotIn("helpdesk",listing)

    def test_daily_backup_leaves_out_every_short_lived_file(self):
        # media-location-policy.md M01: what the storage deletes after one day is
        # not kept in a 35-day copy, nor what waits to be purged after a delete.
        short_lived=self.lifecycle_days()
        self.assertTrue(short_lived)
        kept=("bucket/driver-photos/photo.jpg/xl.meta","bucket/driver-photos/q/photo.jpg/xl.meta",
              ".minio.sys/format.json",".minio.sys/buckets/bucket/.metadata.bin/xl.meta")
        with tempfile.TemporaryDirectory() as directory:
            result,backup=self.run_backup(directory,media_files=(
                *kept,*(f"bucket/{prefix}owner/file/xl.meta" for prefix in short_lived),".minio.sys/tmp/.trash/deleted/part.1"))
            self.assertEqual(result.returncode,0,result.stderr)
            [new]=[p for p in backup.iterdir() if p.name.startswith("daily-")]
            listing=self.media_listing(new).splitlines()
            self.assertEqual(sorted(name for name in listing if not name.endswith("/")),sorted("./"+name for name in kept))

    def test_backups_can_only_be_read_with_the_private_half(self):
        with tempfile.TemporaryDirectory() as directory:
            result,backup=self.run_backup(directory)
            self.assertEqual(result.returncode,0,result.stderr)
            [new]=[p for p in backup.iterdir()]
            self.assertEqual({p.name for p in new.iterdir()},{"db.dump.gpg","media.tar.gpg","SHA256SUMS"})
            self.assertEqual(self.decrypted(new/"db.dump.gpg"),b"PGDMP fixture")
            self.assert_nothing_readable(backup)
        with tempfile.TemporaryDirectory() as directory:
            result,backup=self.run_backup(directory,job="release")
            self.assertEqual(result.returncode,0,result.stderr)
            self.assertEqual({p.name for p in backup.iterdir()},{"pre-test.dump.gpg","pre-test.dump.gpg.sha256"})
            self.assertEqual(self.decrypted(backup/"pre-test.dump.gpg"),b"PGDMP fixture")
            digest=subprocess.check_output(["sha256sum",str(backup/"pre-test.dump.gpg")],text=True).split()[0]
            self.assertEqual((backup/"pre-test.dump.gpg.sha256").read_text().strip(),digest)
        job=self.release_backup_job()
        self.assertIn("\n              mountPath: /backup-key\n              readOnly: true\n",job)
        self.assertIn("\n          configMap:\n            name: abastevo-backup-key\n            optional: true\n",job)

    def test_backup_without_a_usable_key_stops_with_its_reason(self):
        with tempfile.TemporaryDirectory() as directory:
            broken=Path(directory)/"broken.asc"
            broken.write_text("not a key\n")
            for job in ("daily","release"):
                for key in (Path(directory)/"missing.asc",broken):
                    with self.subTest(job=job,key=key.name):
                        result,backup=self.run_backup(directory,job=job,key=key)
                        self.assertNotEqual(result.returncode,0)
                        self.assertIn("ConfigMap abastevo-backup-key",result.stderr)
                        self.assertEqual(list(backup.iterdir()),[])

    def test_backup_that_fails_or_is_killed_leaves_nothing_readable(self):
        # Bigger than the buffers on the way, so a file on the disk would show it.
        dump='printf "PGDMP fixture"; head -c 3000000 /dev/zero'
        for job in ("daily","release"):
            with self.subTest(job=job,end="dump failed"), tempfile.TemporaryDirectory() as directory:
                result,backup=self.run_backup(directory,job=job,stubs={"pg_dump":dump+"; exit 1"})
                self.assertNotEqual(result.returncode,0)
                self.assert_nothing_readable(backup)
            with self.subTest(job=job,end="check failed"), tempfile.TemporaryDirectory() as directory:
                result,backup=self.run_backup(directory,job=job,restore_code=1)
                self.assertNotEqual(result.returncode,0)
                self.assert_nothing_readable(backup)
                self.assertEqual([p for p in backup.rglob("*") if p.name=="SHA256SUMS" or p.suffix==".sha256"],[])
            with self.subTest(job=job,end="killed"), tempfile.TemporaryDirectory() as directory:
                reached=Path(directory)/"reached"
                process,backup=self.start_backup(directory,job=job,stubs={"pg_dump":f'{dump}; touch "{reached}"; exec sleep 60'})
                deadline=time.monotonic()+30
                while not reached.exists() and process.poll() is None and time.monotonic()<deadline:
                    time.sleep(0.02)
                self.assertTrue(reached.exists())
                os.killpg(process.pid,signal.SIGKILL)
                process.communicate()
                self.assertTrue(any(p.is_file() for p in backup.rglob("*")))
                self.assert_nothing_readable(backup)

    def test_daily_backup_accepts_a_file_that_changes_while_it_is_read(self):
        # tar ends with 1 for it and with 2 for an archive that cannot be trusted.
        for code,accepted in ((1,True),(2,False)):
            with self.subTest(code=code), tempfile.TemporaryDirectory() as directory:
                tar=f'PATH=/usr/bin:/bin\ncase " $* " in *" -C "*) tar "$@"; exit {code} ;; esac\nexec tar "$@"'
                result,backup=self.run_backup(directory,stubs={"tar":tar})
                self.assertEqual(result.returncode==0,accepted,result.stderr)
                self.assertEqual([p.name.startswith("daily-") for p in backup.iterdir()],[accepted])

    def test_daily_backup_drops_copies_past_the_35_day_horizon(self):
        # After a long outage the daily count is short, yet nothing older than
        # 35 days survives a successful run.
        with tempfile.TemporaryDirectory() as directory:
            backup=Path(directory)/"backup"
            seeded=dict(self.seed_daily_copies(backup,[1,2,35,36,40,50]))
            result,_=self.run_backup(directory)
            self.assertEqual(result.returncode,0,result.stderr)
            kept={p.name for p in backup.iterdir() if (p/"SHA256SUMS").read_text()=="seed\n"}
            self.assertEqual(kept,{seeded[1],seeded[2],seeded[35]})

    def test_daily_backup_failure_keeps_every_existing_copy(self):
        with tempfile.TemporaryDirectory() as directory:
            backup=Path(directory)/"backup"
            seeded={name for _,name in self.seed_daily_copies(backup,range(1,41))}
            result,_=self.run_backup(directory,restore_code=1)
            self.assertNotEqual(result.returncode,0)
            daily={p.name for p in backup.iterdir() if p.name.startswith("daily-")}
            self.assertEqual(daily,seeded)

    def lifecycle_days(self):
        script=json.loads((ROOT/"storage-configmap.yaml").read_text())["data"]["start.sh"]
        self.assertNotRegex(script,r"mc ilm rule add (?!.*--prefix)")
        self.assertIn("mc ilm import owned/abastevo-dev-photos",script)
        lifecycle=json.loads(script.split("<<'LIFECYCLE'\n",1)[1].split("\nLIFECYCLE",1)[0])
        self.assertTrue(all(rule["Status"]=="Enabled" for rule in lifecycle["Rules"]))
        return {rule["Filter"]["Prefix"]:rule["Expiration"]["Days"] for rule in lifecycle["Rules"]}

    def test_bucket_lifecycle_never_expires_driver_photos(self):
        # B-BR-DRIVER-PHOTO-06: one-day expiry only for short-lived uploads.
        # helpdesk/ has no rule: the retention of B-BR-HELP-10 removes it.
        self.assertEqual(self.lifecycle_days(),{"q/":1,"f/":1,"org/":1,"claims/":1,"training/":1,"helpdesk-q/":1})

    def test_external_bucket_has_the_rules_and_only_the_rights_it_needs(self):
        # B-BR-M07: an external service follows the rules of the own storage, and
        # its one key can do what the product does and nothing else.
        folder=ROOT.parent.parent/"object-storage"
        rules=json.loads((folder/"lifecycle.json").read_text())["Rules"]
        self.assertEqual({r["Filter"]["Prefix"]:r["Expiration"]["Days"] for r in rules},self.lifecycle_days())
        for rule in rules:
            self.assertEqual((set(rule),rule["Status"],set(rule["Filter"]),set(rule["Expiration"])),
                ({"ID","Status","Filter","Expiration"},"Enabled",{"Prefix"},{"Days"}))
        bucket,files="arn:aws:s3:::BUCKET-NAME","arn:aws:s3:::BUCKET-NAME/*"
        access=json.loads((folder/"access-policy.json").read_text())["Statement"]
        self.assertEqual([(s["Effect"],s["Action"],s["Resource"]) for s in access],[
            ("Allow",["s3:ListBucket"],[bucket]),
            ("Allow",["s3:GetObject","s3:PutObject","s3:DeleteObject"],[files])])
        [refusal]=json.loads((folder/"bucket-policy.json").read_text())["Statement"]
        self.assertEqual((refusal["Effect"],refusal["Principal"],refusal["Action"],refusal["Resource"],refusal["Condition"]),
            ("Deny","*","s3:*",[bucket,files],{"Bool":{"aws:SecureTransport":"false"}}))

    def test_render_keeps_shell_variables(self):
        paths=[ROOT/n for n in ("api-deployment.yaml","storage-deployment.yaml","storage-configmap.yaml","storage-service.yaml","storage-networkpolicy.yaml")]
        keys=set()
        for path in paths:
            keys.update(re.findall(r"\$\{([A-Z0-9_]+)\}", path.read_text()))
        with tempfile.TemporaryDirectory() as directory:
            env=Path(directory)/"render.env"
            env.write_text("".join(k+"=fixture-value\n" for k in keys if not k.endswith("_IMAGE"))+"PRIVATE_STORAGE_IMAGE=fixture:local\n")
            state=Path(directory)/"current.json"
            state.write_text(json.dumps({"images":{r:f"ghcr.io/fixture/{r}@sha256:{c*64}" for r,c in (("api","a"),("worker","b"))}}))
            output=subprocess.check_output(["python3",str(ROOT/"render.py"),*map(str,paths)],
                env={**os.environ,"STAGING_RENDER_ENV":str(env),"STAGING_RELEASE_STATE":str(state)},text=True)
            documents=[json.loads(x) for x in output.split("\n---\n")]
            self.assertEqual(len(documents),5)
            script=documents[2]["data"]["start.sh"]
            self.assertIn('$MINIO_ROOT_USER',script)
            self.assertNotIn("${PRIVATE_MEDIA_PATH}",output)
            self.assertEqual([c["image"][-1] for c in documents[0]["spec"]["template"]["spec"]["containers"]],["a","b"])

    def render(self,template,values,state=None):
        with tempfile.TemporaryDirectory() as directory:
            root=Path(directory)
            (root/"t.yaml").write_text(template)
            (root/"render.env").write_text("".join(f"{k}={v}\n" for k,v in values.items()))
            env={**os.environ,"STAGING_RENDER_ENV":str(root/"render.env")}
            env.pop("STAGING_RELEASE_STATE",None)
            if state is not None:
                (root/"current.json").write_text(json.dumps(state))
                env["STAGING_RELEASE_STATE"]=str(root/"current.json")
            return subprocess.run(["python3",str(ROOT/"render.py"),str(root/"t.yaml")],env=env,text=True,capture_output=True)

    def test_render_takes_release_images_from_the_running_release(self):
        # A digest left in the operator's file would roll production back.
        old,new=("ghcr.io/x/api@sha256:"+c*64 for c in "ab")
        refused=self.render("${API_IMAGE}",{"API_IMAGE":old})
        self.assertNotEqual(refused.returncode,0)
        self.assertIn("STAGING_RELEASE_STATE",refused.stderr)
        done=self.render("${API_IMAGE}",{"API_IMAGE":old},{"images":{"api":new}})
        self.assertEqual((done.returncode,done.stdout),(0,new),done.stderr)
        job=self.render((ROOT/"jobs/storage-copy-job.yaml").read_text(),{},{"images":{"api":new}})
        self.assertEqual(job.returncode,0,job.stderr)
        self.assertEqual(json.loads(job.stdout)["spec"]["template"]["spec"]["containers"][0]["image"],new)

    def test_render_refuses_an_image_that_can_change(self):
        pinned="caddy:2.10.2-alpine@sha256:"+"c"*64
        self.assertEqual(self.render("${CADDY_IMAGE}",{"CADDY_IMAGE":pinned}).returncode,0)
        for name,value in (("CADDY_IMAGE","caddy:2.10.2-alpine"),("MONITORING_IMAGE","ghcr.io/x/api:latest"),("CADDY_IMAGE",pinned[:-1])):
            result=self.render("${"+name+"}",{name:value})
            self.assertNotEqual(result.returncode,0,value)
            self.assertIn(f"{name} needs a sha256 digest",result.stderr)
            self.assertEqual(result.stdout,"")
        # Built on the host and never pushed, so no registry digest exists.
        local=self.render("${PRIVATE_STORAGE_IMAGE}",{"PRIVATE_STORAGE_IMAGE":"abastevo-storage:dev-preview"})
        self.assertEqual(local.returncode,0,local.stderr)
        self.assertIn("local image without a digest",local.stderr)

if __name__ == "__main__":
    unittest.main()
