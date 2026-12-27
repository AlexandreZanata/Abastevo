#include "base/thread_checker.hpp"
#include <cassert>
#include <future>
#include <memory>
#include <thread>

// A startup object must have exactly one owner, even during early callbacks.
int main()
{
  const auto ui = std::this_thread::get_id();
  ThreadChecker original;
  std::unique_ptr<ThreadChecker> transferred, ordinary;
  std::promise<void> started, publish;
  auto worker = std::async(std::launch::async, [&] {
    ordinary = std::make_unique<ThreadChecker>();
    {
      ThreadChecker::StartupScope scope(ui);
      transferred = std::make_unique<ThreadChecker>();
      assert(transferred->CalledOnOriginalThread());
      assert(ordinary->CalledOnOriginalThread());
      assert(!original.CalledOnOriginalThread());
      started.set_value();
      publish.get_future().wait();
    }
    assert(!transferred->CalledOnOriginalThread());
    assert(ordinary->CalledOnOriginalThread());
  });
  started.get_future().wait();
  assert(!transferred->CalledOnOriginalThread());
  assert(!ordinary->CalledOnOriginalThread());
  publish.set_value();
  worker.get();
  assert(original.CalledOnOriginalThread());
  assert(transferred->CalledOnOriginalThread());
  assert(!ordinary->CalledOnOriginalThread());
  std::thread stranger([&] { assert(!transferred->CalledOnOriginalThread()); });
  stranger.join();
}
