# SPDX-License-Identifier: GPL-3.0-or-later

cmake_minimum_required(VERSION 3.22)
project(idroid LANGUAGES CXX ASM)

# Just Safari and the ARM64 workflow opt into the same archive utility and
# pinned upstream seek table reader and writer.
option(SAFARI_SEEKABLE "Build the seekable cache utility" OFF)
if(SAFARI_SEEKABLE)
  enable_language(C)
  include(FetchContent)
  set(ZSTD_BUILD_PROGRAMS OFF CACHE BOOL "" FORCE)
  set(ZSTD_BUILD_TESTS OFF CACHE BOOL "" FORCE)
  set(ZSTD_BUILD_SHARED OFF CACHE BOOL "" FORCE)
  set(ZSTD_MULTITHREAD_SUPPORT OFF CACHE BOOL "" FORCE)
  set(ZSTD_LEGACY_SUPPORT OFF CACHE BOOL "" FORCE)
  FetchContent_Declare(zstd
    URL https://codeload.github.com/facebook/zstd/tar.gz/refs/tags/v1.5.7
    URL_HASH SHA256=37d7284556b20954e56e1ca85b80226768902e2edabd3b649e9e72c0c9012ee3
    SOURCE_SUBDIR build/cmake)
  FetchContent_MakeAvailable(zstd)
  set(seek_dir "${zstd_SOURCE_DIR}/contrib/seekable_format")
  add_library(safari_seek STATIC "${seek_dir}/zstdseek_compress.c" "${seek_dir}/zstdseek_decompress.c")
  target_include_directories(safari_seek PUBLIC "${seek_dir}" PRIVATE "${zstd_SOURCE_DIR}/lib/common")
  target_link_libraries(safari_seek PUBLIC libzstd_static)
  add_executable(safari-pack kernel/safari_pack.cpp)
  target_compile_features(safari-pack PRIVATE cxx_std_20)
  target_link_libraries(safari-pack PRIVATE safari_seek)
  # The Linux CI helper runs in the smaller runtime image, without build libraries.
  if(NOT ANDROID)
    target_link_options(safari-pack PRIVATE -static)
  endif()
  configure_file("${zstd_SOURCE_DIR}/LICENSE" zstd-LICENSE.txt COPYONLY)
endif()

# Android arm64 only: configure with the NDK toolchain (scripts/build.sh).
set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)

add_compile_options(-Wall -Wextra -Wno-unused-parameter -fno-exceptions -fno-rtti
                    -fno-stack-protector -U_FORTIFY_SOURCE -D_FORTIFY_SOURCE=0)

# Guest callbacks execute host text with the guest's TLS and reserved x18.
# Atomic operations must not call host runtime dispatch helpers either.
set_source_files_properties(kernel/avc.cpp PROPERTIES COMPILE_OPTIONS "-ffixed-x18;-mno-outline-atomics")

add_executable(ikernel
  kernel/main.cpp
  kernel/avc.cpp
  kernel/log.cpp
  kernel/darwin.cpp
  kernel/diskimage.cpp
  kernel/cred.cpp
  kernel/vm.cpp
  kernel/loader.cpp
  kernel/pacga.cpp
  kernel/commpage.cpp
  kernel/counter.cpp
  kernel/path.cpp
  kernel/device_id.cpp
  kernel/rlimit.cpp
  kernel/identity.cpp
  kernel/signals.cpp
  kernel/isa_compat.cpp
  kernel/entry.S
  kernel/trap.cpp
  kernel/bsd.cpp
  kernel/bsd_aio.cpp
  kernel/bsd_lock.cpp
  kernel/bsd_fd.cpp
  kernel/bsd_sysctl.cpp
  kernel/bsd_proc.cpp
  kernel/bsd_fs.cpp
  kernel/bsd_net.cpp
  kernel/bsd_if.cpp
  kernel/bsd_misc.cpp
  kernel/fileport.cpp
  kernel/codesign.cpp
  kernel/mach.cpp
  kernel/mig.cpp
  kernel/ipc.cpp
  kernel/iosurface.cpp
  kernel/scaler.cpp
  kernel/gpu.cpp
  kernel/shm.cpp
  kernel/sandbox.cpp
  kernel/sem.cpp
  kernel/proc.cpp
  kernel/memobj.cpp
  kernel/iokit.cpp
  kernel/battery.cpp
  kernel/bluetooth.cpp
  kernel/bluetooth_audio.cpp
  kernel/sensors.cpp
  kernel/torch.cpp
  kernel/wifi.cpp
  kernel/hostlink.cpp
  kernel/threads.cpp
  kernel/kevent.cpp
)
target_include_directories(ikernel PRIVATE kernel)
target_link_options(ikernel PRIVATE -static)
if(SAFARI_SEEKABLE)
  target_sources(ikernel PRIVATE kernel/safari_pager.cpp)
  target_compile_definitions(ikernel PRIVATE SAFARI_PAGER)
  target_link_libraries(ikernel PRIVATE safari_seek)
endif()
