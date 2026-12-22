//! Small spherical helpers. Coordinates are degrees unless named `e7`.

const EARTH_M: f64 = 6_371_008.8;

pub fn distance_m(a: (f64, f64), b: (f64, f64)) -> f64 {
    let (lat1, lat2) = (a.0.to_radians(), b.0.to_radians());
    let half_lat = ((b.0 - a.0).to_radians() / 2.0).sin();
    let half_lon = ((b.1 - a.1).to_radians() / 2.0).sin();
    let h = half_lat * half_lat + lat1.cos() * lat2.cos() * half_lon * half_lon;
    2.0 * EARTH_M * h.sqrt().min(1.0).asin()
}

/// Initial bearing in whole degrees, 0..=359, clockwise from north.
pub fn bearing(a: (f64, f64), b: (f64, f64)) -> u16 {
    let (lat1, lat2) = (a.0.to_radians(), b.0.to_radians());
    let delta = (b.1 - a.1).to_radians();
    let y = delta.sin() * lat2.cos();
    let x = lat1.cos() * lat2.sin() - lat1.sin() * lat2.cos() * delta.cos();
    (y.atan2(x).to_degrees().rem_euclid(360.0).round() as u16) % 360
}

/// Smallest angle between two bearings, 0..=180.
pub fn turn(a: u16, b: u16) -> u16 {
    let gap = (i32::from(a) - i32::from(b)).unsigned_abs() as u16 % 360;
    gap.min(360 - gap)
}

/// Distance in metres from `p` to the segment `a`-`b` (local flat frame).
pub fn segment_distance_m(p: (f64, f64), a: (f64, f64), b: (f64, f64)) -> f64 {
    let scale = p.0.to_radians().cos();
    let flat = |q: (f64, f64)| {
        (
            (q.1 - p.1).to_radians() * scale * EARTH_M,
            (q.0 - p.0).to_radians() * EARTH_M,
        )
    };
    let ((ax, ay), (bx, by)) = (flat(a), flat(b));
    let (dx, dy) = (bx - ax, by - ay);
    let length = dx * dx + dy * dy;
    let along = if length > 0.0 {
        (-(ax * dx + ay * dy) / length).clamp(0.0, 1.0)
    } else {
        0.0
    };
    (ax + along * dx).hypot(ay + along * dy)
}

/// Five decimals (about one metre), the precision of the published catalog.
pub fn round5(value: f64) -> f64 {
    (value * 100_000.0).round() / 100_000.0
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn distance_bearing_and_turn() {
        let sao_paulo = (-23.5505, -46.6333);
        let rio = (-22.9068, -43.1729);
        assert!((distance_m(sao_paulo, rio) - 360_750.0).abs() < 1_500.0);
        assert_eq!(bearing((0.0, 0.0), (0.0, 1.0)), 90);
        assert_eq!(bearing((0.0, 0.0), (-1.0, 0.0)), 180);
        assert_eq!(turn(350, 10), 20);
        assert_eq!(turn(59, 239), 180);
    }

    #[test]
    fn segment_distance_clamps_to_the_ends() {
        let a = (-23.0, -46.0);
        let b = (-23.0, -45.99);
        assert!(segment_distance_m((-23.0, -45.995), a, b) < 0.01);
        assert!((segment_distance_m((-23.001, -45.995), a, b) - 111.2).abs() < 0.5);
        assert!(
            (segment_distance_m((-23.0, -45.98), a, b) - distance_m(b, (-23.0, -45.98))).abs()
                < 1.0
        );
    }
}
