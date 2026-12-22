//! Compact driving graph between municipality seats.
//!
//! The classified network is reduced to what a trip between two seats can
//! use: dead ends are dropped, chains are contracted and only edges on a
//! fastest path (with and without avoiding tolls) between seats are kept.
//! Every edge knows its distance, time, road, state and tolls in order.
use super::geo::{bearing, distance_m, segment_distance_m, turn};
use super::network::{OneWay, RoadNetwork, Seat};
use super::tolls::Toll;
use super::{refuse, RoadError};
use crate::ev_geography::StateIndex;
use std::cmp::Reverse;
use std::collections::{BTreeMap, BinaryHeap, HashMap, HashSet};
use std::sync::atomic::{AtomicUsize, Ordering};

pub const GRAPH_MAGIC: &[u8; 6] = b"abrg1\n";
/// Ten hours: a toll is avoided whenever another road exists.
pub const AVOID_TOLL_S: f64 = 36_000.0;
const SNAP_M: f64 = 15_000.0;
const SAME_CITY_M: f64 = 10_000.0;
const MIN_COMPONENT: usize = 10;
const ROUTE_M: f64 = 60.0;
const ROUTE_TURN: u16 = 60;

#[derive(Debug, Clone, PartialEq)]
pub struct Edge {
    pub from: u32,
    pub to: u32,
    pub meters: f64,
    pub seconds: f64,
    pub road: u16,
    /// Index in `StateIndex` order of `ufs`; 255 when unknown.
    pub uf: u8,
    pub tolls: Vec<u16>,
}

#[derive(Debug, Clone, PartialEq)]
pub struct City {
    pub ibge: String,
    pub name: String,
    pub uf: String,
    pub vertex: u32,
    pub access_m: f64,
}

#[derive(Debug, Default)]
pub struct Graph {
    pub vertices: usize,
    pub edges: Vec<Edge>,
    pub cities: Vec<City>,
    pub roads: Vec<String>,
    pub toll_ids: Vec<String>,
}

#[derive(Debug, Clone, PartialEq)]
pub struct Route {
    pub meters: f64,
    pub seconds: f64,
    pub tolls: Vec<u16>,
    pub roads: Vec<u16>,
}

#[derive(Debug, Default, Clone, serde::Serialize)]
pub struct GraphCounts {
    pub raw_vertices: usize,
    pub raw_edges: usize,
    pub reduced_vertices: usize,
    pub reduced_edges: usize,
    pub vertices: usize,
    pub edges: usize,
    pub seats: usize,
    pub seats_without_road: Vec<String>,
    pub tolls_attached: usize,
    pub tolls_off_network: Vec<String>,
}

/// Tolls that charge on arrival at a node, with the bearing they serve.
type NodeTolls = HashMap<u32, Vec<(u16, Option<u16>)>>;
/// Tolls without a node on the network, placed on the segment they touch.
type SegmentTolls = HashMap<(u32, u32), Vec<u16>>;

fn toll_places(
    network: &RoadNetwork,
    tolls: &[Toll],
    counts: &mut GraphCounts,
) -> (NodeTolls, SegmentTolls) {
    let mut on_way = vec![false; network.node_ids.len()];
    for way in &network.ways {
        for node in network.nodes(way) {
            on_way[*node as usize] = true;
        }
    }
    let mut at_nodes = NodeTolls::new();
    let mut loose: Vec<(u16, (f64, f64), Option<u16>)> = Vec::new();
    let mut attached = vec![false; tolls.len()];
    let bearings: HashMap<(i64, i64), Option<u16>> = tolls
        .iter()
        .flat_map(|toll| &toll.points)
        .map(|(lat, lon, travel)| ((key5(*lat), key5(*lon)), *travel))
        .collect();
    for (index, toll) in tolls.iter().enumerate() {
        for id in &toll.nodes {
            let Some(node) = network
                .node_ids
                .binary_search(id)
                .ok()
                .filter(|node| on_way[*node])
            else {
                continue;
            };
            let point = network.point(node as u32);
            let travel = bearings
                .get(&(key5(point.0), key5(point.1)))
                .copied()
                .flatten();
            at_nodes
                .entry(node as u32)
                .or_default()
                .push((index as u16, travel));
            attached[index] = true;
        }
        if !attached[index] {
            loose.extend(
                toll.points
                    .iter()
                    .map(|(lat, lon, travel)| (index as u16, (*lat, *lon), *travel)),
            );
        }
    }
    let cell = |p: (f64, f64)| ((p.0 / 0.01).floor() as i32, (p.1 / 0.01).floor() as i32);
    let mut wanted: HashMap<(i32, i32), Vec<usize>> = HashMap::new();
    for (at, (_, point, _)) in loose.iter().enumerate() {
        let (x, y) = cell(*point);
        for (dx, dy) in (-3..=3).flat_map(|dx| (-3..=3).map(move |dy| (dx, dy))) {
            wanted.entry((x + dx, y + dy)).or_default().push(at);
        }
    }
    let mut on_segments = SegmentTolls::new();
    for way in &network.ways {
        for pair in network.nodes(way).windows(2) {
            let (a, b) = (network.point(pair[0]), network.point(pair[1]));
            for at in wanted.get(&cell(a)).into_iter().flatten() {
                let (index, point, travel) = loose[*at];
                if segment_distance_m(point, a, b) > ROUTE_M {
                    continue;
                }
                let forward = bearing(a, b);
                for (from, to, heading, open) in [
                    (pair[0], pair[1], forward, way.oneway != OneWay::Reverse),
                    (
                        pair[1],
                        pair[0],
                        (forward + 180) % 360,
                        way.oneway != OneWay::Forward,
                    ),
                ] {
                    if open && travel.is_none_or(|travel| turn(travel, heading) <= ROUTE_TURN) {
                        on_segments.entry((from, to)).or_default().push(index);
                        attached[usize::from(index)] = true;
                    }
                }
            }
        }
    }
    counts.tolls_attached = attached.iter().filter(|a| **a).count();
    counts.tolls_off_network = tolls
        .iter()
        .zip(&attached)
        .filter(|(_, a)| !**a)
        .map(|(toll, _)| toll.id.clone())
        .collect();
    (at_nodes, on_segments)
}

fn key5(value: f64) -> i64 {
    (value * 100_000.0).round() as i64
}

struct Raw {
    points: Vec<(f64, f64)>,
    edges: Vec<Edge>,
}

fn raw_graph(
    network: &RoadNetwork,
    tolls: &[Toll],
    geography: &StateIndex,
    ufs: &[&str],
    counts: &mut GraphCounts,
) -> Raw {
    let (at_nodes, on_segments) = toll_places(network, tolls, counts);
    let mut uses = vec![0u8; network.node_ids.len()];
    for way in &network.ways {
        let nodes = network.nodes(way);
        for node in nodes {
            uses[*node as usize] = uses[*node as usize].saturating_add(1);
        }
        for end in [nodes[0], nodes[nodes.len() - 1]] {
            uses[end as usize] = uses[end as usize].saturating_add(2);
        }
    }
    let mut vertex = vec![u32::MAX; uses.len()];
    let mut points = Vec::new();
    for (node, count) in uses.iter().enumerate() {
        if *count >= 2 {
            vertex[node] = points.len() as u32;
            points.push(network.point(node as u32));
        }
    }
    let states: Vec<u8> = points
        .iter()
        .map(|point| {
            let uf = geography.classify(point.0, point.1).uf;
            uf.and_then(|uf| ufs.iter().position(|known| *known == uf))
                .map_or(255, |at| at as u8)
        })
        .collect();
    let mut edges = Vec::new();
    for way in &network.ways {
        let nodes = network.nodes(way);
        let mut start = 0;
        for end in 1..nodes.len() {
            if vertex[nodes[end] as usize] == u32::MAX {
                continue;
            }
            let part = &nodes[start..=end];
            start = end;
            let meters: f64 = part
                .windows(2)
                .map(|p| distance_m(network.point(p[0]), network.point(p[1])))
                .sum();
            let (from, to) = (
                vertex[part[0] as usize],
                vertex[part[part.len() - 1] as usize],
            );
            if from == to {
                continue;
            }
            let seconds = meters * 3.6 / f64::from(way.speed_kmh);
            let uf = if states[from as usize] == 255 {
                states[to as usize]
            } else {
                states[from as usize]
            };
            let charged = |path: &mut dyn Iterator<Item = u32>| {
                let mut found: Vec<u16> = Vec::new();
                let mut previous = path.next();
                for node in path {
                    let Some(before) = previous.replace(node) else {
                        continue;
                    };
                    if let Some(list) = on_segments.get(&(before, node)) {
                        found.extend(list);
                    }
                    let Some(list) = at_nodes.get(&node) else {
                        continue;
                    };
                    let heading = bearing(network.point(before), network.point(node));
                    found.extend(
                        list.iter()
                            .filter(|(_, travel)| {
                                travel.is_none_or(|travel| turn(travel, heading) <= ROUTE_TURN)
                            })
                            .map(|(index, _)| *index),
                    );
                }
                found.dedup();
                found
            };
            let mut add = |from, to, charged: Vec<u16>| {
                // Lanes charged by distance run beside free lanes of the same
                // road: a route between cities takes the free ones.
                if charged.iter().any(|at| tolls[usize::from(*at)].by_distance) {
                    return;
                }
                edges.push(Edge {
                    from,
                    to,
                    meters,
                    seconds,
                    road: way.road,
                    uf,
                    tolls: charged,
                });
            };
            if way.oneway != OneWay::Reverse {
                add(from, to, charged(&mut part.iter().copied()));
            }
            if way.oneway != OneWay::Forward {
                add(to, from, charged(&mut part.iter().rev().copied()));
            }
        }
    }
    Raw { points, edges }
}

/// Strongly connected component of every vertex (iterative Kosaraju).
fn components(size: usize, edges: &[Edge]) -> Vec<u32> {
    let forward = Adjacency::new(size, edges, |edge| (edge.from, edge.to));
    let backward = Adjacency::new(size, edges, |edge| (edge.to, edge.from));
    let mut order = Vec::with_capacity(size);
    let mut seen = vec![false; size];
    let mut stack: Vec<(u32, usize)> = Vec::new();
    for root in 0..size as u32 {
        if seen[root as usize] {
            continue;
        }
        seen[root as usize] = true;
        stack.push((root, 0));
        while let Some((at, next)) = stack.pop() {
            match forward.of(at).get(next) {
                Some((to, _)) => {
                    stack.push((at, next + 1));
                    if !seen[*to as usize] {
                        seen[*to as usize] = true;
                        stack.push((*to, 0));
                    }
                }
                None => order.push(at),
            }
        }
    }
    let mut component = vec![u32::MAX; size];
    let mut count = 0;
    let mut pending = Vec::new();
    for root in order.into_iter().rev() {
        if component[root as usize] != u32::MAX {
            continue;
        }
        component[root as usize] = count;
        pending.push(root);
        while let Some(at) = pending.pop() {
            for (to, _) in backward.of(at) {
                if component[*to as usize] == u32::MAX {
                    component[*to as usize] = count;
                    pending.push(*to);
                }
            }
        }
        count += 1;
    }
    component
}

/// Compressed adjacency: `(neighbour, edge index)` lists.
struct Adjacency {
    start: Vec<u32>,
    list: Vec<(u32, u32)>,
}

impl Adjacency {
    fn new(size: usize, edges: &[Edge], ends: impl Fn(&Edge) -> (u32, u32)) -> Self {
        let mut start = vec![0u32; size + 1];
        for edge in edges {
            start[ends(edge).0 as usize + 1] += 1;
        }
        for at in 0..size {
            start[at + 1] += start[at];
        }
        let mut next = start.clone();
        let mut list = vec![(0, 0); edges.len()];
        for (index, edge) in edges.iter().enumerate() {
            let (from, to) = ends(edge);
            list[next[from as usize] as usize] = (to, index as u32);
            next[from as usize] += 1;
        }
        Self { start, list }
    }

    fn of(&self, vertex: u32) -> &[(u32, u32)] {
        &self.list[self.start[vertex as usize] as usize..self.start[vertex as usize + 1] as usize]
    }
}

fn join(first: &Edge, second: &Edge) -> Edge {
    let mut tolls = first.tolls.clone();
    tolls.extend(&second.tolls);
    tolls.dedup();
    Edge {
        from: first.from,
        to: second.to,
        meters: first.meters + second.meters,
        seconds: first.seconds + second.seconds,
        road: first.road,
        uf: first.uf,
        tolls,
    }
}

/// Remove dead ends and contract pass-through vertices that are not `kept`.
fn reduce(size: usize, edges: Vec<Edge>, kept: &[bool]) -> Vec<Edge> {
    let mut slots: Vec<Option<Edge>> = edges.into_iter().map(Some).collect();
    let mut out: Vec<Vec<u32>> = vec![Vec::new(); size];
    let mut inn: Vec<Vec<u32>> = vec![Vec::new(); size];
    for (index, edge) in slots.iter().enumerate() {
        let edge = edge.as_ref().unwrap();
        out[edge.from as usize].push(index as u32);
        inn[edge.to as usize].push(index as u32);
    }
    let mut queue: Vec<u32> = (0..size as u32).collect();
    while let Some(at) = queue.pop() {
        let v = at as usize;
        if kept[v] || (out[v].is_empty() && inn[v].is_empty()) {
            continue;
        }
        let get = |index: &u32| slots[*index as usize].as_ref().unwrap();
        let mut neighbours: Vec<u32> = out[v]
            .iter()
            .map(|e| get(e).to)
            .chain(inn[v].iter().map(|e| get(e).from))
            .collect();
        neighbours.sort_unstable();
        neighbours.dedup();
        let dead = neighbours.len() < 2 || out[v].is_empty() || inn[v].is_empty();
        let mut joined = Vec::new();
        if !dead {
            let alike = |a: &Edge, b: &Edge| a.road == b.road && a.uf == b.uf;
            match (inn[v].as_slice(), out[v].as_slice()) {
                ([a], [b]) if alike(get(a), get(b)) => joined.push(join(get(a), get(b))),
                ([a, b], [c, d]) if neighbours.len() == 2 => {
                    // Two-way street: pair each entry with the exit to the other side.
                    for entry in [a, b] {
                        for exit in [c, d] {
                            if get(entry).from != get(exit).to && alike(get(entry), get(exit)) {
                                joined.push(join(get(entry), get(exit)));
                            }
                        }
                    }
                    if joined.len() != 2 {
                        continue;
                    }
                }
                _ => continue,
            }
        }
        for index in out[v].drain(..).chain(inn[v].drain(..)).collect::<Vec<_>>() {
            if let Some(edge) = slots[index as usize].take() {
                out[edge.from as usize].retain(|e| *e != index);
                inn[edge.to as usize].retain(|e| *e != index);
            }
        }
        for edge in joined {
            // Parallel edges with the same tolls: only the faster one stays.
            let twin = out[edge.from as usize].iter().copied().find(|e| {
                let other = slots[*e as usize].as_ref().unwrap();
                other.to == edge.to && other.tolls == edge.tolls
            });
            if let Some(twin) = twin {
                let other = slots[twin as usize].as_mut().unwrap();
                if edge.seconds < other.seconds {
                    *other = edge;
                }
                continue;
            }
            let index = slots.len() as u32;
            out[edge.from as usize].push(index);
            inn[edge.to as usize].push(index);
            slots.push(Some(edge));
        }
        queue.extend(neighbours);
    }
    slots.into_iter().flatten().collect()
}

/// Renumber the used vertices breadth first, so that neighbours get close
/// numbers: the search stays in cache and the file is smaller. `pins` follow.
fn compact(size: usize, edges: &mut [Edge], pins: &mut [City]) -> usize {
    let mut near: Vec<Vec<u32>> = vec![Vec::new(); size];
    let mut present = vec![false; size];
    for edge in edges.iter() {
        near[edge.from as usize].push(edge.to);
        near[edge.to as usize].push(edge.from);
        present[edge.from as usize] = true;
        present[edge.to as usize] = true;
    }
    for city in pins.iter() {
        present[city.vertex as usize] = true;
    }
    let mut names = vec![u32::MAX; size];
    let mut order: Vec<u32> = Vec::new();
    for first in 0..size {
        if !present[first] || names[first] != u32::MAX {
            continue;
        }
        names[first] = order.len() as u32;
        let mut next = order.len();
        order.push(first as u32);
        while next < order.len() {
            let mut around = std::mem::take(&mut near[order[next] as usize]);
            around.sort_unstable();
            for at in around {
                if names[at as usize] == u32::MAX {
                    names[at as usize] = order.len() as u32;
                    order.push(at);
                }
            }
            next += 1;
        }
    }
    for edge in edges.iter_mut() {
        edge.from = names[edge.from as usize];
        edge.to = names[edge.to as usize];
    }
    for city in pins.iter_mut() {
        city.vertex = names[city.vertex as usize];
    }
    order.len()
}

struct Search {
    cost: Vec<f64>,
    via: Vec<u32>,
    touched: Vec<u32>,
}

impl Search {
    fn new(size: usize) -> Self {
        Self {
            cost: vec![f64::INFINITY; size],
            via: vec![u32::MAX; size],
            touched: Vec::new(),
        }
    }

    fn run(
        &mut self,
        adjacency: &Adjacency,
        edges: &[Edge],
        from: u32,
        to: Option<u32>,
        penalty: f64,
    ) {
        for at in self.touched.drain(..) {
            self.cost[at as usize] = f64::INFINITY;
            self.via[at as usize] = u32::MAX;
        }
        let mut heap = BinaryHeap::new();
        self.cost[from as usize] = 0.0;
        self.touched.push(from);
        heap.push(Reverse((0u64, from)));
        while let Some(Reverse((cost, at))) = heap.pop() {
            if (cost as f64) > (self.cost[at as usize] * 1_000.0).round() {
                continue;
            }
            if to == Some(at) {
                return;
            }
            for (next, index) in adjacency.of(at) {
                let edge = &edges[*index as usize];
                let total =
                    self.cost[at as usize] + edge.seconds + penalty * edge.tolls.len() as f64;
                if total + 1e-6 < self.cost[*next as usize] {
                    if self.cost[*next as usize].is_infinite() {
                        self.touched.push(*next);
                    }
                    self.cost[*next as usize] = total;
                    self.via[*next as usize] = *index;
                    heap.push(Reverse(((total * 1_000.0).round() as u64, *next)));
                }
            }
        }
    }
}

/// Edges on a fastest path between any two seats, for both preferences.
fn used_edges(size: usize, edges: &[Edge], seats: &[u32], threads: usize) -> Vec<bool> {
    let adjacency = Adjacency::new(size, edges, |edge| (edge.from, edge.to));
    let next = AtomicUsize::new(0);
    let parts: Vec<Vec<bool>> = std::thread::scope(|scope| {
        let workers: Vec<_> = (0..threads.max(1))
            .map(|_| {
                scope.spawn(|| {
                    let mut used = vec![false; edges.len()];
                    let mut search = Search::new(size);
                    let mut stamp = vec![0u32; size];
                    let mut round = 0;
                    loop {
                        let at = next.fetch_add(1, Ordering::Relaxed);
                        let Some(seat) = seats.get(at) else {
                            return used;
                        };
                        if at.is_multiple_of(500) {
                            eprintln!("routes: {at} of {} origins", seats.len());
                        }
                        for penalty in [0.0, AVOID_TOLL_S] {
                            round += 1;
                            search.run(&adjacency, edges, *seat, None, penalty);
                            for target in seats {
                                let mut walk = *target;
                                while stamp[walk as usize] != round {
                                    stamp[walk as usize] = round;
                                    let via = search.via[walk as usize];
                                    if via == u32::MAX {
                                        break;
                                    }
                                    used[via as usize] = true;
                                    walk = edges[via as usize].from;
                                }
                            }
                        }
                    }
                })
            })
            .collect();
        workers
            .into_iter()
            .map(|worker| worker.join().expect("search worker"))
            .collect()
    });
    (0..edges.len())
        .map(|at| parts.iter().any(|part| part[at]))
        .collect()
}

/// Seats of municipalities whose boundary has no seat on the map, by hand.
const REVIEWED_SEATS: [(&str, f64, f64); 2] = [
    ("3140308", -19.712, -42.733),
    ("5300108", -15.7942, -47.8822),
];

/// Snap every seat to the road network. The main component wins inside the
/// same municipality; an island keeps its own roads and gets no route.
fn snap(
    raw: &Raw,
    network: &RoadNetwork,
    geography: &StateIndex,
    names: &BTreeMap<String, (String, String)>,
    counts: &mut GraphCounts,
) -> Vec<City> {
    let component = components(raw.points.len(), &raw.edges);
    let mut sizes: HashMap<u32, usize> = HashMap::new();
    for id in &component {
        *sizes.entry(*id).or_default() += 1;
    }
    let main = sizes
        .iter()
        .max_by_key(|(id, size)| (**size, Reverse(**id)))
        .map(|(id, _)| *id);
    let cell = |p: (f64, f64)| ((p.0 / 0.05).floor() as i32, (p.1 / 0.05).floor() as i32);
    let mut grid: HashMap<(i32, i32), Vec<u32>> = HashMap::new();
    for (at, point) in raw.points.iter().enumerate() {
        if sizes[&component[at]] >= MIN_COMPONENT {
            grid.entry(cell(*point)).or_default().push(at as u32);
        }
    }
    let mapped: HashSet<&str> = network.seats.iter().map(|s| s.ibge.as_str()).collect();
    let reviewed = REVIEWED_SEATS
        .iter()
        .filter(|(ibge, _, _)| !mapped.contains(ibge))
        .map(|(ibge, lat, lon)| Seat {
            ibge: ibge.to_string(),
            lat: *lat,
            lon: *lon,
        });
    let mut seats: Vec<Seat> = network.seats.iter().cloned().chain(reviewed).collect();
    seats.sort_by(|a, b| a.ibge.cmp(&b.ibge));
    let mut cities = Vec::new();
    for seat in &seats {
        let Some((name, uf)) = names.get(&seat.ibge) else {
            continue;
        };
        counts.seats += 1;
        let point = (seat.lat, seat.lon);
        let (x, y) = cell(point);
        let mut near: Vec<(f64, u32)> = (-3..=3)
            .flat_map(|dx| (-3..=3).map(move |dy| (x + dx, y + dy)))
            .filter_map(|cell| grid.get(&cell))
            .flatten()
            .map(|at| (distance_m(point, raw.points[*at as usize]), *at))
            .filter(|(distance, _)| *distance <= SNAP_M)
            .collect();
        near.sort_by(|a, b| a.0.total_cmp(&b.0).then(a.1.cmp(&b.1)));
        let on_main = near
            .iter()
            .take_while(|(distance, _)| *distance <= SAME_CITY_M)
            .filter(|(_, at)| Some(component[*at as usize]) == main)
            .take(200)
            .find(|(_, at)| {
                let (lat, lon) = raw.points[*at as usize];
                geography.classify(lat, lon).municipality_code.as_deref() == Some(&seat.ibge)
            });
        match on_main.or(near.first()) {
            Some((access_m, vertex)) => cities.push(City {
                ibge: seat.ibge.clone(),
                name: name.clone(),
                uf: uf.clone(),
                vertex: *vertex,
                access_m: *access_m,
            }),
            None => counts
                .seats_without_road
                .push(format!("{} {name}/{uf}", seat.ibge)),
        }
    }
    cities
}

pub fn build(
    network: &RoadNetwork,
    tolls: &[Toll],
    geography: &StateIndex,
    names: &BTreeMap<String, (String, String)>,
    ufs: &[&str],
    threads: usize,
) -> Result<(Graph, GraphCounts), RoadError> {
    if tolls.len() > usize::from(u16::MAX) {
        return refuse("toll budget exceeded");
    }
    let seats: HashSet<&str> = network
        .seats
        .iter()
        .map(|seat| seat.ibge.as_str())
        .chain(REVIEWED_SEATS.iter().map(|(ibge, _, _)| *ibge))
        .collect();
    if let Some((ibge, (name, uf))) = names
        .iter()
        .find(|(ibge, _)| !seats.contains(ibge.as_str()))
    {
        return refuse(format!("{ibge} {name}/{uf} has no seat on the map"));
    }
    let mut counts = GraphCounts::default();
    let raw = raw_graph(network, tolls, geography, ufs, &mut counts);
    counts.raw_vertices = raw.points.len();
    counts.raw_edges = raw.edges.len();
    let mut cities = snap(&raw, network, geography, names, &mut counts);
    if cities.is_empty() {
        return refuse("no municipality reaches the road network");
    }
    let kept = |size: usize, cities: &[City]| {
        let mut kept = vec![false; size];
        for city in cities {
            kept[city.vertex as usize] = true;
        }
        kept
    };
    let size = raw.points.len();
    let mut edges = reduce(size, raw.edges, &kept(size, &cities));
    let size = compact(size, &mut edges, &mut cities);
    counts.reduced_vertices = size;
    counts.reduced_edges = edges.len();
    eprintln!("graph: {size} vertices, {} edges", edges.len());
    let mut seats: Vec<u32> = cities.iter().map(|city| city.vertex).collect();
    seats.sort_unstable();
    seats.dedup();
    let used = used_edges(size, &edges, &seats, threads);
    let edges = edges
        .into_iter()
        .zip(used)
        .filter(|(_, used)| *used)
        .map(|(edge, _)| edge)
        .collect();
    let mut edges = reduce(size, edges, &kept(size, &cities));
    let vertices = compact(size, &mut edges, &mut cities);
    edges.sort_by(|a, b| {
        (a.from, a.to)
            .cmp(&(b.from, b.to))
            .then(a.seconds.total_cmp(&b.seconds))
            .then(a.meters.total_cmp(&b.meters))
    });
    counts.vertices = vertices;
    counts.edges = edges.len();
    let graph = Graph {
        vertices,
        edges,
        cities,
        roads: network.refs.clone(),
        toll_ids: tolls.iter().map(|toll| toll.id.clone()).collect(),
    };
    Ok((graph, counts))
}

impl Graph {
    pub fn route(&self, from: &str, to: &str, avoid_tolls: bool) -> Option<Route> {
        let city = |ibge: &str| self.cities.iter().find(|city| city.ibge == ibge);
        let (from, to) = (city(from)?, city(to)?);
        let adjacency = Adjacency::new(self.vertices, &self.edges, |edge| (edge.from, edge.to));
        let mut search = Search::new(self.vertices);
        search.run(
            &adjacency,
            &self.edges,
            from.vertex,
            Some(to.vertex),
            if avoid_tolls { AVOID_TOLL_S } else { 0.0 },
        );
        let mut path = Vec::new();
        let mut at = to.vertex;
        while at != from.vertex {
            let via = search.via[at as usize];
            if via == u32::MAX {
                return None;
            }
            path.push(&self.edges[via as usize]);
            at = self.edges[via as usize].from;
        }
        let mut route = Route {
            meters: 0.0,
            seconds: 0.0,
            tolls: Vec::new(),
            roads: Vec::new(),
        };
        for edge in path.into_iter().rev() {
            route.meters += edge.meters;
            route.seconds += edge.seconds;
            route.tolls.extend(&edge.tolls);
            route.roads.push(edge.road);
        }
        route.tolls.dedup();
        route.roads.dedup();
        Some(route)
    }

    /// `abrg1`: LEB128 integers; the layout is described in
    /// `docs/architecture/sources/road-costs.md`.
    pub fn encode(&self, ufs: &[&str]) -> Vec<u8> {
        let mut out = GRAPH_MAGIC.to_vec();
        let used: BTreeMap<u16, u64> = {
            let mut used: BTreeMap<u16, u64> =
                self.edges.iter().map(|edge| (edge.road, 0)).collect();
            for (new, value) in used.values_mut().enumerate() {
                *value = new as u64;
            }
            used
        };
        strings(&mut out, ufs.iter().copied());
        strings(
            &mut out,
            used.keys()
                .map(|road| self.roads[usize::from(*road)].as_str()),
        );
        strings(&mut out, self.toll_ids.iter().map(String::as_str));
        number(&mut out, self.cities.len() as u64);
        for city in &self.cities {
            number(&mut out, city.ibge.parse().unwrap_or(0));
            text(&mut out, &city.name);
            number(
                &mut out,
                ufs.iter().position(|uf| *uf == city.uf).unwrap_or(255) as u64,
            );
            number(&mut out, u64::from(city.vertex));
            number(&mut out, city.access_m.round() as u64);
        }
        number(&mut out, self.vertices as u64);
        let mut at = 0;
        for vertex in 0..self.vertices as u32 {
            let end = at
                + self.edges[at..]
                    .iter()
                    .take_while(|edge| edge.from == vertex)
                    .count();
            number(&mut out, (end - at) as u64);
            for edge in &self.edges[at..end] {
                let gap = i64::from(edge.to) - i64::from(vertex);
                number(&mut out, ((gap << 1) ^ (gap >> 63)) as u64);
                number(&mut out, edge.meters.round() as u64);
                number(&mut out, (edge.seconds * 10.0).round() as u64);
                number(&mut out, used[&edge.road]);
                number(&mut out, u64::from(edge.uf));
                number(&mut out, edge.tolls.len() as u64);
                for toll in &edge.tolls {
                    number(&mut out, u64::from(*toll));
                }
            }
            at = end;
        }
        out
    }
}

fn number(out: &mut Vec<u8>, mut value: u64) {
    while value >= 0x80 {
        out.push(value as u8 | 0x80);
        value >>= 7;
    }
    out.push(value as u8);
}

fn text(out: &mut Vec<u8>, value: &str) {
    number(out, value.len() as u64);
    out.extend_from_slice(value.as_bytes());
}

fn strings<'a>(out: &mut Vec<u8>, values: impl ExactSizeIterator<Item = &'a str>) {
    number(out, values.len() as u64);
    for value in values {
        text(out, value);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn edge(from: u32, to: u32, km: f64, road: u16, tolls: &[u16]) -> Edge {
        Edge {
            from,
            to,
            meters: km * 1_000.0,
            seconds: km * 36.0,
            road,
            uf: 0,
            tolls: tolls.to_vec(),
        }
    }

    fn city(ibge: &str, vertex: u32) -> City {
        City {
            ibge: ibge.into(),
            name: ibge.into(),
            uf: "SP".into(),
            vertex,
            access_m: 0.0,
        }
    }

    fn graph(edges: Vec<Edge>, vertices: usize) -> Graph {
        Graph {
            vertices,
            edges,
            cities: vec![city("1", 0), city("2", 2)],
            roads: vec!["".into(), "BR-116".into()],
            toll_ids: vec!["a".into(), "b".into()],
        }
    }

    #[test]
    fn chains_contract_and_keep_distance_and_toll_order() {
        let edges = vec![
            edge(0, 1, 10.0, 1, &[0]),
            edge(1, 2, 5.0, 1, &[0, 1]),
            edge(2, 1, 5.0, 1, &[1]),
            edge(1, 0, 10.0, 1, &[]),
            edge(1, 3, 1.0, 1, &[]),
            edge(3, 1, 1.0, 1, &[]),
        ];
        let reduced = reduce(4, edges, &[true, false, true, false]);
        assert_eq!(reduced.len(), 2);
        let there = reduced.iter().find(|e| e.from == 0).unwrap();
        assert_eq!(
            (there.meters, there.tolls.as_slice()),
            (15_000.0, &[0u16, 1][..])
        );
        assert_eq!(reduced.iter().find(|e| e.from == 2).unwrap().tolls, vec![1]);
    }

    #[test]
    fn a_road_change_stops_the_contraction() {
        let edges = vec![edge(0, 1, 1.0, 1, &[]), edge(1, 2, 1.0, 0, &[])];
        assert_eq!(reduce(3, edges, &[true, false, true]).len(), 2);
    }

    #[test]
    fn avoiding_tolls_takes_the_longer_free_road() {
        let graph = graph(
            vec![
                edge(0, 2, 100.0, 1, &[0]),
                edge(0, 1, 90.0, 0, &[]),
                edge(1, 2, 90.0, 0, &[]),
            ],
            3,
        );
        let fast = graph.route("1", "2", false).unwrap();
        assert_eq!(
            (fast.meters, fast.tolls.len(), fast.roads.as_slice()),
            (100_000.0, 1, &[1u16][..])
        );
        let free = graph.route("1", "2", true).unwrap();
        assert_eq!((free.meters, free.tolls.len()), (180_000.0, 0));
        assert!(graph.route("2", "1", false).is_none());
    }

    #[test]
    fn only_edges_between_seats_survive() {
        let edges = vec![
            edge(0, 1, 1.0, 1, &[]),
            edge(1, 2, 1.0, 1, &[]),
            edge(0, 2, 5.0, 1, &[]),
            edge(2, 0, 9.0, 1, &[1]),
            edge(1, 3, 1.0, 1, &[]),
        ];
        assert_eq!(
            used_edges(4, &edges, &[0, 2], 2),
            vec![true, true, false, true, false]
        );
    }

    #[test]
    fn numbering_follows_the_neighbours_and_skips_unused_vertices() {
        let mut edges = vec![
            edge(2, 9, 1.0, 1, &[]),
            edge(9, 4, 2.0, 1, &[]),
            edge(5, 7, 3.0, 1, &[]),
        ];
        let mut pins = vec![city("1", 4), city("2", 6)];
        assert_eq!(compact(10, &mut edges, &mut pins), 6);
        let ends: Vec<_> = edges.iter().map(|e| (e.from, e.to)).collect();
        assert_eq!(ends, [(0, 1), (1, 2), (3, 4)]);
        assert_eq!((pins[0].vertex, pins[1].vertex), (2, 5));
    }

    #[test]
    fn a_route_between_cities_leaves_the_express_lanes_alone() {
        use super::super::network::{TollNode, Way};
        let boundary = br#"{"type":"FeatureCollection","features":[{"type":"Feature","properties":{"codarea":"3550308"},"geometry":{"type":"Polygon","coordinates":[[[-47.0,-24.0],[-46.0,-24.0],[-46.0,-23.0],[-47.0,-23.0],[-47.0,-24.0]]]}}]}"#;
        let way = |nodes| Way {
            oneway: OneWay::Forward,
            speed_kmh: 90,
            classified: true,
            road: 1,
            nodes,
        };
        let gantry = |id, lat: f64| TollNode {
            id,
            gantry: true,
            lat,
            lon: -46.5,
            tags: BTreeMap::new(),
        };
        // 0 -> 1 through an express gantry (2) or through a plaza (3).
        let network = RoadNetwork {
            node_ids: vec![10, 11, 12, 13],
            coords: vec![
                (-235_000_000, -466_000_000),
                (-235_000_000, -464_000_000),
                (-235_000_000, -465_000_000),
                (-235_010_000, -465_000_000),
            ],
            ways: vec![way(0..3), way(3..6)],
            way_nodes: vec![0, 2, 1, 0, 3, 1],
            refs: vec![String::new(), "BR-116".into()],
            tolls: vec![gantry(12, -23.5), gantry(13, -23.501)],
            seats: Vec::new(),
        };
        let toll = |id: i64, lat, by_distance| Toll {
            by_distance,
            nodes: vec![id],
            points: vec![(lat, -46.5, None)],
            ..Toll::sample()
        };
        let edges = |express| {
            let tolls = [toll(12, -23.5, express), toll(13, -23.501, false)];
            let geography = StateIndex::from_bytes(boundary).unwrap();
            let mut counts = GraphCounts::default();
            raw_graph(&network, &tolls, &geography, &["SP"], &mut counts).edges
        };
        let tolls_of = |edges: Vec<Edge>| edges.into_iter().map(|e| e.tolls).collect::<Vec<_>>();
        assert_eq!(tolls_of(edges(false)), [[0], [1]]);
        assert_eq!(tolls_of(edges(true)), [[1]]);
    }

    #[test]
    fn components_split_one_way_traps() {
        let found = components(
            4,
            &[
                edge(0, 1, 1.0, 0, &[]),
                edge(1, 0, 1.0, 0, &[]),
                edge(1, 2, 1.0, 0, &[]),
                edge(3, 0, 1.0, 0, &[]),
            ],
        );
        assert_eq!(found[0], found[1]);
        assert!(found[2] != found[0] && found[3] != found[0]);
    }

    #[test]
    fn numbers_are_leb128() {
        let mut out = Vec::new();
        number(&mut out, 300);
        assert_eq!(out, vec![0xAC, 0x02]);
        let bytes = graph(vec![edge(0, 2, 1.0, 1, &[1])], 3).encode(&["SP"]);
        assert!(bytes.starts_with(GRAPH_MAGIC));
    }
}
