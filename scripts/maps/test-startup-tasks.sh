#!/usr/bin/env bash
# Exercise the patched CoMaps UI gate on a Linux host with a JDK and a C compiler.
set -euo pipefail

if [[ $# != 2 || $1 != --source || -z $2 ]]; then
  echo "Usage: $0 --source PATCHED_COMAPS_DIR" >&2
  exit 2
fi
ui="$2/android/sdk/src/main/java/app/organicmaps/sdk/util/concurrency/UiThread.java"
[[ -f "$ui" ]] || { echo "Missing $ui" >&2; exit 2; }
jdk=${JAVA_HOME:-}
if [[ -z "$jdk" ]] && command -v javac >/dev/null; then
  jdk=$(dirname "$(dirname "$(realpath "$(command -v javac)")")")
fi
if [[ ! -x "$jdk/bin/javac" || ! -f "$jdk/include/linux/jni_md.h" ]]; then
  echo "Set JAVA_HOME to a Linux JDK with JNI headers." >&2
  exit 2
fi

work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
cat > "$work/Keep.java" <<'JAVA'
package androidx.annotation;
public @interface Keep {}
JAVA
cat > "$work/Looper.java" <<'JAVA'
package android.os;
public final class Looper {
  private static final Looper MAIN = new Looper();
  private final Thread thread = Thread.currentThread();
  public static Looper getMainLooper() { return MAIN; }
  public Thread getThread() { return thread; }
}
JAVA
cat > "$work/Handler.java" <<'JAVA'
package android.os;
import java.util.concurrent.ConcurrentLinkedQueue;

public final class Handler {
  private static final ConcurrentLinkedQueue<Runnable> queue = new ConcurrentLinkedQueue<>();
  public Handler(Looper looper) {}
  public boolean post(Runnable task) { return queue.add(task); }
  public boolean postDelayed(Runnable task, long delay) { return post(task); }
  public void removeCallbacks(Runnable task) { queue.removeIf(item -> item == task); }
  public static void drain() {
    for (Runnable item; (item = queue.poll()) != null; ) item.run();
  }
}
JAVA

# The test enters the real private callback from JNI. Opaque 64-bit ids stand
# in for pointers. Only the native endpoints for consuming them are replaced.
cat > "$work/tasks.c" <<'C'
#include <jni.h>

JNIEXPORT void JNICALL Java_StartupTasks_forward(JNIEnv *env, jclass test, jlong id) {
  jclass ui = (*env)->FindClass(env, "app/organicmaps/sdk/util/concurrency/UiThread");
  if (!ui) return;
  jmethodID forward = (*env)->GetStaticMethodID(env, ui, "forwardToMainThread", "(J)V");
  if (forward) (*env)->CallStaticVoidMethod(env, ui, forward, id);
}

static void record(JNIEnv *env, jlong id, jboolean discarded) {
  jclass test = (*env)->FindClass(env, "StartupTasks");
  if (!test) return;
  jmethodID callback = (*env)->GetStaticMethodID(env, test, "record", "(JZ)V");
  if (callback) (*env)->CallStaticVoidMethod(env, test, callback, id, discarded);
}

JNIEXPORT void JNICALL Java_app_organicmaps_sdk_util_concurrency_UiThread_nativeProcessTask(
    JNIEnv *env, jclass ui, jlong id) {
  record(env, id, JNI_FALSE);
}
JNIEXPORT void JNICALL Java_app_organicmaps_sdk_util_concurrency_UiThread_nativeDiscardTask(
    JNIEnv *env, jclass ui, jlong id) {
  record(env, id, JNI_TRUE);
}
C

cat > "$work/StartupTasks.java" <<'JAVA'
import android.os.Handler;
import app.organicmaps.sdk.util.concurrency.UiThread;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.FutureTask;
import java.util.concurrent.TimeUnit;

public final class StartupTasks {
  private static native void forward(long id);
  private static final List<Long> ran = new ArrayList<>(), discarded = new ArrayList<>();
  private static final long first = 0x1_0000_0003L, second = 1L, third = 2L, later = 0x2_0000_0003L;

  private static synchronized void record(long id, boolean discard) {
    if (!discard && !UiThread.isUiThread()) throw new AssertionError("Task ran off the UI thread");
    if (discard && Thread.holdsLock(UiThread.class))
      throw new AssertionError("Native destructors can call JNI; discard must release the queue monitor");
    (discard ? discarded : ran).add(id);
  }

  private static void fromWorker(long id) throws Exception {
    FutureTask<Void> done = new FutureTask<>(() -> forward(id), null);
    Thread worker = new Thread(done, "framework-worker");
    worker.setDaemon(true);
    worker.start();
    done.get(5, TimeUnit.SECONDS);
  }

  private static void expect(List<Long> processed, List<Long> released) {
    if (!ran.equals(processed) || discarded.size() != released.size() || !discarded.containsAll(released))
      throw new AssertionError("Expected processed=" + processed + ", discarded=" + released
          + "; got processed=" + ran + ", discarded=" + discarded);
  }

  public static void main(String[] args) throws Exception {
    System.loadLibrary("startup_tasks");
    UiThread.beginFrameworkStartup();
    fromWorker(first);
    forward(second);
    fromWorker(third);
    Handler.drain(); // Even a complete UI turn cannot run tasks while construction is pending.
    expect(List.of(), List.of());

    if ("success".equals(args[0])) {
      UiThread.finishFrameworkStartup();
      fromWorker(later);
      expect(List.of(), List.of()); // Never re-enter bindings synchronously.
      Handler.drain();
      expect(List.of(first, second, third, later), List.of());
    } else {
      UiThread.abortFrameworkStartup();
      Handler.drain();
      expect(List.of(), List.of(first, second, third));
      try {
        UiThread.beginFrameworkStartup();
        throw new AssertionError("A partially constructed framework cannot be restarted");
      } catch (IllegalStateException expected) {
        // A terminal failure must also reject a retry.
      }
      fromWorker(later);
      forward(5L);
      Handler.drain();
      expect(List.of(), List.of(first, second, third, later, 5L));
    }
    System.out.println("UiThread startup " + args[0] + " passed: processed=" + ran + ", discarded=" + discarded);
  }
}
JAVA

"$jdk/bin/javac" -proc:none -classpath "$work" -d "$work" "$work"/*.java "$ui"
"${CC:-cc}" -std=c11 -fPIC -shared -I"$jdk/include" -I"$jdk/include/linux" \
  "$work/tasks.c" -o "$work/libstartup_tasks.so"
# A terminal failure is process-wide. Each scenario starts with a new VM.
for scenario in success abort; do
  "$jdk/bin/java" -Xcheck:jni -Djava.library.path="$work" -cp "$work" StartupTasks "$scenario"
done
