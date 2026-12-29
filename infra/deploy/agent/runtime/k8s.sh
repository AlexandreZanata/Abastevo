#!/usr/bin/env bash
# Kubernetes runtime adapter for the staging deploy executor.
# shellcheck disable=SC2034
#
# All cluster mutation lives behind these functions. The dry-run path never
# sources this file. Jobs carry ttlSecondsAfterFinished=86400 and backoffLimit=0.

# The activation runbook sources this file alone.
declare -F log >/dev/null || log() {
    printf 'abastevo-deploy-agent: %s\n' "$*" >&2
}

# A failed call leaves its last lines in the journal: "job failed" alone does
# not tell a quota from a lost permission. Credentials in an address are cut.
runtime_kubectl() {
    local errors code=0
    { errors="$("${ABASTEVO_KUBECTL:-kubectl}" "$@" 2>&1 >&3 3>&-)" || code=$?; } 3>&1
    (( code == 0 )) || runtime_log_tail "kubectl" <<<"$errors"
    return "$code"
}

runtime_log_tail() {
    local source="$1" line
    while IFS= read -r line; do
        [[ -z "$line" ]] || log "$source: $line"
    done < <(tail -n 3 | sed -E 's#://[^@/[:space:]]+@#://***@#g' | cut -c1-300)
}

runtime_apply_job() {
    runtime_kubectl apply -f - >/dev/null
}

# Waits for the end of a Job, good or bad: a Job that failed in two seconds must
# not cost the whole timeout. A read that fails is not an answer about the Job.
runtime_wait_job() {
    local namespace="$1" job="$2" timeout="$3" state
    local deadline=$((SECONDS + timeout))
    while (( SECONDS < deadline )); do
        state="$(runtime_kubectl -n "$namespace" get job "$job" -o json \
            | jq -r '[.status.conditions[]? | select(.status == "True") | .type]
                | if index("Complete") then "complete" elif index("Failed") then "failed" else "" end')" || state=""
        case "$state" in
            complete) return 0 ;;
            failed)
                log "job $job failed"
                runtime_kubectl -n "$namespace" logs --pod-running-timeout=5s "job/$job" | runtime_log_tail "$job" || true
                return 1
                ;;
        esac
        sleep 2
    done
    log "job $job did not finish in ${timeout}s"
    return 1
}

# The cluster ends a Job before the agent stops waiting for it. A migration that
# went on alone would change the schema of a release already marked as refused.
runtime_job_deadline() {
    local timeout="$1"
    printf '%d\n' $((timeout > 60 ? timeout - 15 : timeout))
}

# Informational only. The executor never uses this annotation as the gate.
runtime_schema_annotation() {
    local namespace="$1" deployment="$2"
    runtime_kubectl -n "$namespace" get deployment "$deployment" -o json \
        | jq -r '.metadata.annotations["abastevo.com/schema-version"] // empty'
}

# Prints "<version>|<t or f>|<seconds>": the schema version, whether the server
# is a standby, and the age of the last transaction that a standby applied
# (empty when it applied none). An incomplete answer is a failure.
runtime_schema_state() {
    local namespace="$1" job="$2" image="$3" secret="$4" sha="$5" timeout="$6"
    if ! runtime_kubectl apply -f - >/dev/null <<YAML
apiVersion: batch/v1
kind: Job
metadata:
  name: $job
  namespace: $namespace
  labels:
    app.kubernetes.io/managed-by: abastevo-deploy-agent
    abastevo.com/release-sha: "$sha"
    abastevo.com/role: schema
spec:
  backoffLimit: 0
  activeDeadlineSeconds: $(runtime_job_deadline "$timeout")
  ttlSecondsAfterFinished: 86400
  template:
    metadata:
      labels:
        app.kubernetes.io/managed-by: abastevo-deploy-agent
        abastevo.com/role: schema
    spec:
      automountServiceAccountToken: false
      restartPolicy: Never
      terminationGracePeriodSeconds: 10
      securityContext:
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: schema
          image: $image
          imagePullPolicy: IfNotPresent
          env:
            - name: ANPFUEL_DATABASE_URL
              valueFrom:
                secretKeyRef:
                  name: $secret
                  key: ANPFUEL_DATABASE_URL
          securityContext:
            allowPrivilegeEscalation: false
            capabilities:
              drop: ["ALL"]
          command: ["sh", "-c", "psql \"\$ANPFUEL_DATABASE_URL\" -tA -c 'SELECT max(version) FROM schema_migrations' -c 'SELECT pg_is_in_recovery(), floor(extract(epoch FROM clock_timestamp() - pg_last_xact_replay_timestamp()))'"]
YAML
    then
        return 1
    fi
    runtime_wait_job "$namespace" "$job" "$timeout" || return 1
    local answer version server
    answer="$(runtime_kubectl -n "$namespace" logs "job/$job")" || return 1
    version="$(grep -E '^[0-9]{6}$' <<<"$answer" | tail -n 1)"
    server="$(grep -E '^[tf]\|-?[0-9]*$' <<<"$answer" | tail -n 1)"
    [[ -n "$version" && -n "$server" ]] || return 1
    printf '%s|%s\n' "$version" "$server"
}

runtime_backup() {
    local namespace="$1" job="$2" image="$3" secret="$4" backup_dir="$5" backup_name="$6" sha="$7" timeout="$8"
    if ! runtime_kubectl apply -f - >/dev/null <<YAML
apiVersion: batch/v1
kind: Job
metadata:
  name: $job
  namespace: $namespace
  labels:
    app.kubernetes.io/managed-by: abastevo-deploy-agent
    abastevo.com/release-sha: "$sha"
    abastevo.com/role: backup
spec:
  backoffLimit: 0
  activeDeadlineSeconds: $(runtime_job_deadline "$timeout")
  ttlSecondsAfterFinished: 86400
  template:
    metadata:
      labels:
        app.kubernetes.io/managed-by: abastevo-deploy-agent
        abastevo.com/role: backup
    spec:
      automountServiceAccountToken: false
      restartPolicy: Never
      terminationGracePeriodSeconds: 10
      securityContext:
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: backup
          image: $image
          imagePullPolicy: IfNotPresent
          env:
            - name: ANPFUEL_DATABASE_URL
              valueFrom:
                secretKeyRef:
                  name: $secret
                  key: ANPFUEL_DATABASE_URL
          securityContext:
            allowPrivilegeEscalation: false
            capabilities:
              drop: ["ALL"]
              # The dump directory belongs to the agent's user, mode 700.
              add: ["DAC_OVERRIDE"]
          command:
            - bash
            - -c
            - |
              set -euo pipefail
              tmp="\$(mktemp -d)"
              encrypt() { gpg --batch --quiet --homedir "\$tmp" --trust-model always --compress-algo none --recipient-file /backup-key/backup-public.asc --encrypt; }
              if ! encrypt < /dev/null > /dev/null; then echo "backup refused: ConfigMap abastevo-backup-key has no usable public key" >&2; exit 1; fi
              out="/backup/$backup_name.dump.gpg"
              # Checked and encrypted in one pass: the disk never holds a readable copy.
              mkfifo "\$tmp/check"
              { pg_restore --list > /dev/null && cat > /dev/null; } < "\$tmp/check" &
              check=\$!
              pg_dump "\$ANPFUEL_DATABASE_URL" -Fc --exclude-table-data=public.account_export_chunks --exclude-table-data=public.identity_challenges --exclude-table-data=public.identity_rate_windows --exclude-table-data=public.account_email_codes --exclude-table-data=public.helpdesk_web_codes --exclude-table-data=public.fiscal_journal_permits | tee "\$tmp/check" | encrypt > "\$out"
              wait "\$check"
              sha256sum "\$out" | cut -d' ' -f1 > "\$out.sha256"
          volumeMounts:
            - name: backup
              mountPath: /backup
            - name: backup-key
              mountPath: /backup-key
              readOnly: true
      volumes:
        - name: backup
          hostPath:
            path: $backup_dir
            type: Directory
        # Optional, so that a missing key ends the Job at once with its reason.
        - name: backup-key
          configMap:
            name: abastevo-backup-key
            optional: true
YAML
    then
        return 1
    fi
    runtime_wait_job "$namespace" "$job" "$timeout" || return 1
}

runtime_migrate() {
    local namespace="$1" job="$2" image="$3" secret="$4" sha="$5" timeout="$6"
    if ! runtime_kubectl apply -f - >/dev/null <<YAML
apiVersion: batch/v1
kind: Job
metadata:
  name: $job
  namespace: $namespace
  labels:
    app.kubernetes.io/managed-by: abastevo-deploy-agent
    abastevo.com/release-sha: "$sha"
    abastevo.com/role: migrate
spec:
  backoffLimit: 0
  activeDeadlineSeconds: $(runtime_job_deadline "$timeout")
  ttlSecondsAfterFinished: 86400
  template:
    metadata:
      labels:
        app.kubernetes.io/managed-by: abastevo-deploy-agent
        abastevo.com/role: migrate
    spec:
      automountServiceAccountToken: false
      restartPolicy: Never
      terminationGracePeriodSeconds: 10
      securityContext:
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: migrate
          image: $image
          imagePullPolicy: IfNotPresent
          env:
            - name: ANPFUEL_DATABASE_URL
              valueFrom:
                secretKeyRef:
                  name: $secret
                  key: ANPFUEL_DATABASE_URL
          securityContext:
            allowPrivilegeEscalation: false
            capabilities:
              drop: ["ALL"]
YAML
    then
        return 1
    fi
    runtime_wait_job "$namespace" "$job" "$timeout" || return 1
    runtime_kubectl -n "$namespace" logs "job/$job"
}

runtime_quota_cpu_headroom_milli() {
    local namespace="$1" quota="$2" hard used hard_milli used_milli
    hard="$(runtime_kubectl -n "$namespace" get resourcequota "$quota" -o json \
        | jq -r '.status.hard["limits.cpu"] // .spec.hard["limits.cpu"] // empty')"
    used="$(runtime_kubectl -n "$namespace" get resourcequota "$quota" -o json \
        | jq -r '.status.used["limits.cpu"] // "0"')"
    [[ -n "$hard" ]] || return 1
    hard_milli="$(cpu_to_milli "$hard")" || return 1
    used_milli="$(cpu_to_milli "$used")" || return 1
    if (( hard_milli > used_milli )); then
        printf '%d\n' $((hard_milli - used_milli))
    else
        printf '0\n'
    fi
}

cpu_to_milli() {
    local value="$1"
    case "$value" in
        *m) printf '%d\n' "${value%m}" ;;
        *.*) awk -v x="$value" 'BEGIN { printf "%d\n", x * 1000 }' ;;
        ''|*[!0-9]*) return 1 ;;
        *) printf '%d\n' $((value * 1000)) ;;
    esac
}

runtime_deployment_images() {
    local namespace="$1" deployment="$2"
    runtime_kubectl -n "$namespace" get deployment "$deployment" -o json \
        | jq -c '[.spec.template.spec.containers[] | {name, image, imagePullPolicy}]'
}

runtime_deployment_strategy() {
    local namespace="$1" deployment="$2"
    runtime_kubectl -n "$namespace" get deployment "$deployment" -o json \
        | jq -c '.spec.strategy.rollingUpdate // {}'
}

runtime_patch_strategy() {
    local namespace="$1" deployment="$2" max_surge="$3" max_unavailable="$4"
    runtime_kubectl -n "$namespace" patch deployment "$deployment" --type=merge \
        -p "{\"spec\":{\"strategy\":{\"type\":\"RollingUpdate\",\"rollingUpdate\":{\"maxSurge\":$max_surge,\"maxUnavailable\":$max_unavailable}}}}" \
        >/dev/null
}

runtime_set_image() {
    local namespace="$1" deployment="$2" container="$3" image="$4"
    runtime_kubectl -n "$namespace" set image "deployment/$deployment" \
        "$container=$image" >/dev/null || return 1
    RUNTIME_IMAGE_SET=1
    runtime_kubectl -n "$namespace" patch deployment "$deployment" --type=strategic \
        -p "{\"spec\":{\"template\":{\"spec\":{\"containers\":[{\"name\":\"$container\",\"imagePullPolicy\":\"IfNotPresent\"}]}}}}" \
        >/dev/null || return 1
}

runtime_set_images() {
    local namespace="$1" deployment="$2" api_container="$3" api_image="$4" worker_container="$5" worker_image="$6"
    runtime_kubectl -n "$namespace" set image "deployment/$deployment" \
        "$api_container=$api_image" "$worker_container=$worker_image" >/dev/null || return 1
    RUNTIME_IMAGE_SET=1
    runtime_kubectl -n "$namespace" patch deployment "$deployment" --type=strategic \
        -p "{\"spec\":{\"template\":{\"spec\":{\"containers\":[{\"name\":\"$api_container\",\"imagePullPolicy\":\"IfNotPresent\"},{\"name\":\"$worker_container\",\"imagePullPolicy\":\"IfNotPresent\"}]}}}}" \
        >/dev/null || return 1
}

runtime_annotate_source() {
    local namespace="$1" deployment="$2" sha="$3" schema="$4"
    runtime_kubectl -n "$namespace" patch deployment "$deployment" --type=merge \
        -p "{\"metadata\":{\"annotations\":{\"abastevo.com/source-revision\":\"$sha\",\"abastevo.com/api-source-revision\":\"$sha\",\"abastevo.com/worker-source-revision\":\"$sha\",\"abastevo.com/schema-floor\":\"$schema\"}}}" \
        >/dev/null
}

runtime_rollout_status() {
    local namespace="$1" deployment="$2" timeout="$3"
    runtime_kubectl -n "$namespace" rollout status "deployment/$deployment" \
        --timeout="${timeout}s" >/dev/null
}

# A surge rollout ends while the replaced pod still drains and still answers
# through kept connections; a check made then may test the old release.
runtime_wait_drained() {
    local namespace="$1" deployment="$2" timeout="$3" selector left waited=0
    selector="$(runtime_kubectl -n "$namespace" get deployment "$deployment" -o json \
        | jq -r '.spec.selector.matchLabels // {} | to_entries | map(.key + "=" + .value) | join(",")')" || return 1
    [[ -n "$selector" ]] || return 1
    while true; do
        left="$(runtime_kubectl -n "$namespace" get pods -l "$selector" -o json \
            | jq '[.items[] | select(.metadata.deletionTimestamp != null)] | length')" || return 1
        [[ "$left" == "0" ]] && return 0
        (( waited < timeout )) || return 1
        sleep 2
        waited=$((waited + 2))
    done
}

runtime_rollout_undo() {
    local namespace="$1" deployment="$2"
    local revision="${3:-}"
    local args=()
    [[ -z "$revision" ]] || args+=("--to-revision=$revision")
    runtime_kubectl -n "$namespace" rollout undo "deployment/$deployment" "${args[@]}" >/dev/null
}

# Reads only namespace-local deployment/quota; output contains resource numbers.
runtime_check_surge_capacity() {
    local deployment quota
    deployment="$(runtime_kubectl -n "$ABASTEVO_NAMESPACE" get deployment "$ABASTEVO_API_DEPLOYMENT" -o json)" || return 1
    quota="$(runtime_kubectl -n "$ABASTEVO_NAMESPACE" get resourcequota "$ABASTEVO_SURGE_RESOURCE_QUOTA" -o json)" || return 1
    jq -n --argjson deployment "$deployment" --argjson quota "$quota" \
        '{deployment:$deployment,quota:$quota}' \
        | python3 "$ABASTEVO_LIBDIR/surge-capacity.py" >/dev/null
}
