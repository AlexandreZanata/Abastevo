package app.organicmaps.sdk;

import android.content.Context;
import android.content.ContextWrapper;
import androidx.annotation.NonNull;
import androidx.annotation.Nullable;
import androidx.lifecycle.DefaultLifecycleObserver;
import androidx.lifecycle.LifecycleOwner;
import app.organicmaps.sdk.location.LocationHelper;

/** Abastevo bridge to the package-private SDK map lifecycle. */
public final class MapViewHelper {
  private MapViewHelper() {}

  public static MapView create(@NonNull Context context, @NonNull LocationHelper helper) {
    return create(context, helper, null);
  }

  public static MapView create(
      @NonNull Context context,
      @NonNull LocationHelper helper,
      @Nullable Runnable onRenderingReady
  ) {
    return create(context, helper, onRenderingReady, null);
  }

  public static MapView create(@NonNull Context context, @NonNull LocationHelper helper,
      @Nullable Runnable onRenderingReady, @Nullable Runnable onRenderingInitialized) {
    return create(context, helper, onRenderingReady, onRenderingInitialized, null);
  }

  public static MapView create(@NonNull Context context, @NonNull LocationHelper helper,
      @Nullable Runnable onRenderingReady, @Nullable Runnable onRenderingInitialized,
      @Nullable Runnable onRenderingFailed) {
    Context host = context;
    while (!(host instanceof LifecycleOwner) && host instanceof ContextWrapper) {
      Context base = ((ContextWrapper) host).getBaseContext();
      if (base == host) break;
      host = base;
    }
    if (!(host instanceof LifecycleOwner)) {
      throw new IllegalArgumentException("Map surface requires an AndroidX lifecycle host");
    }
    LifecycleMapView view = new LifecycleMapView(context, (LifecycleOwner) host);
    view.getMap().setLocationHelper(helper);
    if (onRenderingFailed != null) {
      // SDK reports both initial creation and later attachment failures on Main.
      view.getMap().setCallbackUnsupported(() -> {
        if (!view.isAttachedToWindow() || view.rejected) return;
        view.rejected = true;
        onRenderingFailed.run();
      });
    }
    if (onRenderingReady != null) {
      view.getMap().setMapRenderingListener(new MapRenderingListener() {
        @Override public void onRenderingCreated() {
          if (!view.rejected) onRenderingReady.run();
        }
        @Override public void onRenderingRestored() {
          if (view.rejected) return;
          onRenderingReady.run();
          if (onRenderingInitialized != null) onRenderingInitialized.run();
        }
        @Override public void onRenderingInitializationFinished() {
          // Native context initialization can finish after onRenderingCreated.
          // Queue through the View so viewport work stays on Android Main.
          view.post(() -> {
            if (!view.isAttachedToWindow() || view.rejected) return;
            onRenderingReady.run();
            if (onRenderingInitialized != null) onRenderingInitialized.run();
          });
        }
      });
    }
    return view;
  }

  private static final class LifecycleMapView extends MapView {
    private boolean rejected;
    private final LifecycleOwner owner;
    private final DefaultLifecycleObserver observer = new DefaultLifecycleObserver() {
      @Override public void onStart(@NonNull LifecycleOwner source) { getMap().onStart(); }
      @Override public void onResume(@NonNull LifecycleOwner source) { getMap().onResume(); }
      @Override public void onPause(@NonNull LifecycleOwner source) { getMap().onPause(); }
      @Override public void onStop(@NonNull LifecycleOwner source) { getMap().onStop(); }
    };

    LifecycleMapView(Context context, LifecycleOwner owner) {
      super(context);
      this.owner = owner;
      getMap().onCreate(false);
    }

    @Override protected void onAttachedToWindow() {
      super.onAttachedToWindow();
      owner.getLifecycle().addObserver(observer);
    }

    @Override protected void onDetachedFromWindow() {
      // SurfaceView releases buffers inside super; stop native drawing first.
      getMap().onPause();
      getMap().onStop();
      owner.getLifecycle().removeObserver(observer);
      super.onDetachedFromWindow();
    }
  }
}
