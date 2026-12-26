cmake_minimum_required(VERSION 3.22.1)
project(abastevo_navigation LANGUAGES CXX)

add_library(abastevo_navigation SHARED navigator.cpp navigator_jni.cpp)
target_compile_features(abastevo_navigation PRIVATE cxx_std_17)
target_compile_options(abastevo_navigation PRIVATE -Wall -Wextra -Werror -fvisibility=hidden)
target_link_options(abastevo_navigation PRIVATE "-Wl,-z,max-page-size=16384" "-Wl,--exclude-libs,ALL")
