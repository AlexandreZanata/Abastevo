#include "navigator.hpp"

#include <jni.h>
#include <memory>

namespace {
using road::Navigator;
constexpr jsize frameSize = 15;
} // namespace

// The private Kotlin owner serializes lifetime and calls. No native callbacks
// cross monitors. Copy input in bulk so the VM never pins arrays during a search.
extern "C" JNIEXPORT jlong JNICALL
Java_com_anpfuel_maps_engine_NavigationJni_create(JNIEnv* env, jobject, jdoubleArray coordinates,
                                                  jdouble meters) {
    if (coordinates == nullptr) return 0;
    const auto count = env->GetArrayLength(coordinates);
    if (count < 4 || count % 2 || count > static_cast<jsize>(road::maxPoints * 2)) return 0;
    try {
        std::vector<double> input(count);
        env->GetDoubleArrayRegion(coordinates, 0, count, input.data());
        if (env->ExceptionCheck()) return 0;
        std::vector<road::Point> points;
        points.reserve(count / 2);
        for (int i = 0; i < count; i += 2) points.push_back({input[i], input[i + 1]});
        auto route = std::make_unique<Navigator>();
        if (!route->bind(points, meters)) return 0;
        return reinterpret_cast<jlong>(route.release());
    } catch (...) {
        return 0;
    }
}

extern "C" JNIEXPORT void JNICALL
Java_com_anpfuel_maps_engine_NavigationJni_destroy(JNIEnv*, jobject, jlong handle) {
    delete reinterpret_cast<Navigator*>(handle);
}

extern "C" JNIEXPORT jboolean JNICALL
Java_com_anpfuel_maps_engine_NavigationJni_advance(JNIEnv* env, jobject, jlong handle,
        jdouble lat, jdouble lon, jdouble accuracy, jdouble speed, jdouble bearing,
        jlong timestamp, jlong now, jboolean relocated, jdoubleArray output) {
    if (!handle || !output || env->GetArrayLength(output) != frameSize) return JNI_FALSE;
    auto* nav = reinterpret_cast<Navigator*>(handle);
    const auto f = nav->update({{lat, lon}, accuracy, speed, bearing, timestamp}, now, relocated == JNI_TRUE);
    if (!f) return JNI_FALSE;
    const double values[] = {f->position.lat, f->position.lon, f->bridgeCourse(), f->speed,
        f->remaining, f->traveled, f->percent, f->lateral, f->lookAhead, f->camera.lat,
        f->camera.lon, static_cast<double>(f->zoom), static_cast<double>(f->segment),
        f->offRoute ? 1.0 : 0.0, f->snapped ? 1.0 : 0.0};
    static_assert(sizeof(values) / sizeof(double) == frameSize);
    env->SetDoubleArrayRegion(output, 0, frameSize, values);
    return env->ExceptionCheck() ? JNI_FALSE : JNI_TRUE;
}

extern "C" JNIEXPORT jintArray JNICALL
Java_com_anpfuel_maps_engine_NavigationJni_fastest(JNIEnv* env, jobject, jint count, jint from,
                                                   jint to, jintArray entries, jdoubleArray lengths) {
    if (!entries || !lengths) return nullptr;
    const jsize size = env->GetArrayLength(lengths);
    if (size <= 0 || size > static_cast<jsize>(road::maxLegs) ||
        env->GetArrayLength(entries) != size * 3) return nullptr;
    try {
        std::vector<jint> data(size * 3);
        std::vector<double> meters(size);
        env->GetIntArrayRegion(entries, 0, size * 3, data.data());
        if (env->ExceptionCheck()) return nullptr;
        env->GetDoubleArrayRegion(lengths, 0, size, meters.data());
        if (env->ExceptionCheck()) return nullptr;
        std::vector<road::Leg> legs;
        legs.reserve(size);
        for (int i = 0; i < size; ++i) {
            legs.push_back({data[3 * i], data[3 * i + 1], data[3 * i + 2], meters[i]});
        }
        const auto route = road::fastest(count, from, to, legs);
        if (route.empty()) return nullptr;
        const auto result = env->NewIntArray(static_cast<jsize>(route.size()));
        if (result) env->SetIntArrayRegion(result, 0, static_cast<jsize>(route.size()), route.data());
        return result;
    } catch (...) {
        return nullptr;
    }
}
