#include "drape_frontend/route_frame_budget.hpp"

#include <cassert>
#include <deque>
#include <iostream>
#include <vector>

#ifdef NDEBUG
#error Navigation frame tests require assertions
#endif

namespace
{
struct Frame
{
  double elapsed = 0.040;
  double cost = 0.0001;
  int calls = 0;
  bool switchMode = false;
  std::deque<int> queue;
  std::vector<int> handled;

  void Fill(int count)
  {
    for (int i = 0; i < count; ++i)
      queue.push_back(i);
  }

  void Process(bool navigating, double interval = 0.030)
  {
    df::ProcessFrameMessages([&] { return navigating; }, interval, [&] { return elapsed; }, [&] {
      ++calls;
      if (queue.empty())
        return false;
      handled.push_back(queue.front());
      queue.pop_front();
      if (switchMode && calls == 1)
        navigating = !navigating;
      elapsed += cost;
      return true;
    });
  }
};
}  // namespace

int main()
{
  Frame frame;
  frame.Fill(60);
  frame.Process(true);
  if (frame.handled.size() != 12)
  {
    std::cerr << "Late route frame processed " << frame.handled.size() << " of 60 messages, expected 12\n";
    return 1;
  }
  for (int i = 0; i < 4; ++i)
    frame.Process(true);
  assert(frame.queue.empty() && frame.handled.size() == 60);
  for (int i = 0; i < 60; ++i)
    assert(frame.handled[i] == i);

  Frame browse;
  browse.Fill(60);
  browse.Process(false);
  assert(browse.calls == 1 && browse.handled.size() == 1);

  Frame slow;
  slow.Fill(20);
  slow.cost = 0.00075;
  slow.Process(true);
  assert(slow.calls == 3 && slow.handled.size() == 3);

  Frame expensive;
  expensive.Fill(5);
  expensive.cost = 0.004;
  expensive.Process(true);
  assert(expensive.calls == 1);

  Frame empty;
  empty.Process(true);
  assert(empty.calls == 1 && empty.handled.empty());
  empty.Fill(2);
  empty.Process(true);
  assert(empty.calls == 4 && empty.handled.size() == 2);

  for (bool navigation : {false, true})
  {
    Frame spare;
    spare.elapsed = 0.020;
    spare.Fill(23);
    spare.Process(navigation);
    assert(spare.calls == 24 && spare.handled.size() == 23);

    Frame crossing;
    crossing.elapsed = 0.025;
    crossing.cost = 0.0011;
    crossing.Fill(80);
    crossing.Process(navigation);
    assert(crossing.calls == 5);
  }

  for (bool navigation : {false, true})
  {
    Frame edge;
    edge.elapsed = 0.02915;
    edge.cost = 0.00015;
    edge.Fill(30);
    edge.Process(navigation);
    assert(edge.calls == (navigation ? 12 : 6));

    Frame modeChange;
    modeChange.switchMode = true;
    modeChange.Fill(20);
    modeChange.Process(navigation);
    if (modeChange.calls != (navigation ? 1 : 12))
    {
      std::cerr << "Used the old navigation state after processing a mode change\n";
      return 1;
    }
  }

  std::cout << "Route frame order, time, count, idle and browsing checks passed\n";
}
