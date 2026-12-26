//! Drive the operator command through its real parser and graph builder.
use station_prep::road::network::{OneWay, RoadNetwork, Seat, Way};
use std::process::{Command, Stdio};

#[test]
fn check_and_stage_reviewed_road_sources() {
    let mut child = Command::new("python3")
        .args([
            "-IB",
            "scripts/tests/road_refresh_scenario.py",
            env!("CARGO_BIN_EXE_prepare_road_costs"),
        ])
        .stdin(Stdio::piped())
        .spawn()
        .unwrap();
    let mut road = RoadNetwork {
        node_ids: (1..=12).collect(),
        coords: (0..12).map(|i| (0, i * 100_000)).collect(),
        refs: vec![String::new(), "BR-116".into()],
        ..Default::default()
    };
    for i in 0..11 {
        road.way_nodes.extend([i, i + 1]);
        let end = road.way_nodes.len();
        road.ways.push(Way {
            oneway: OneWay::Both,
            speed_kmh: 80,
            classified: true,
            road: 1,
            nodes: end - 2..end,
        });
    }
    for (code, lon) in [("3500001", 0.0), ("3500002", 0.11)] {
        road.seats.push(Seat {
            ibge: code.into(),
            lat: 0.0,
            lon,
        });
    }
    road.save(&mut child.stdin.take().unwrap()).unwrap();
    assert!(child.wait().unwrap().success());
}
