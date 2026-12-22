//! OpenStreetMap PBF to the private road-network work file.
use station_prep::road::network;
use std::io::BufWriter;
use std::path::Path;

fn main() -> Result<(), Box<dyn std::error::Error>> {
    let args: Vec<String> = std::env::args().collect();
    let [_, pbf, out] = args.as_slice() else {
        return Err("usage: extract_road_network BRAZIL.osm.pbf NEW_NETWORK_FILE".into());
    };
    let file = std::fs::OpenOptions::new()
        .write(true)
        .create_new(true)
        .open(out)?;
    let network = match network::extract(Path::new(pbf)) {
        Ok(network) => network,
        Err(error) => {
            std::fs::remove_file(out)?;
            return Err(error.into());
        }
    };
    let mut writer = BufWriter::new(file);
    network.save(&mut writer)?;
    std::io::Write::flush(&mut writer)?;
    println!(
        "{}",
        serde_json::json!({"ways": network.ways.len(), "nodes": network.node_ids.len(), "tolls": network.tolls.len(), "seats": network.seats.len()})
    );
    Ok(())
}
