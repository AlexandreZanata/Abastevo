// Build a two-level ABMAP2 archive from node-first, author-free osmconvert
// XML on stdin. Only drivable roads enter the tiles. Expat (MIT) rejects
// DTDs here and zlib supplies independent gzip members for range reads.
#include <expat.h>
#include <zlib.h>

#include <algorithm>
#include <array>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <filesystem>
#include <fstream>
#include <iostream>
#include <map>
#include <memory>
#include <stdexcept>
#include <string>
#include <string_view>
#include <vector>

namespace fs = std::filesystem;
using std::string;
using std::string_view;
using Cell = std::pair<int, int>;
using Position = std::pair<uint64_t, uint64_t>;
constexpr int step = 200000;
constexpr unsigned buckets = 256;

static void require(bool test, const char* message) {
    if (!test) throw std::runtime_error(message);
}

static std::ofstream output(const fs::path& file) {
    std::ofstream stream;
    stream.exceptions(std::ios::badbit | std::ios::failbit);
    stream.open(file, std::ios::binary);
    return stream;
}

static int floor_div(int n, int divisor) {
    return n / divisor - (n % divisor < 0);
}

static int coordinate(string_view s, int limit) {
    bool neg = !s.empty() && s.front() == '-';
    if (neg) s.remove_prefix(1);
    int64_t n = 0;
    int decimals = -1, digits = 0;
    for (char ch : s) {
        if (ch == '.' && decimals < 0 && digits) {
            decimals = 0;
            continue;
        }
        require(ch >= '0' && ch <= '9' && ++digits <= 10, "Invalid coordinates");
        if (decimals >= 0) ++decimals;
        n = 10 * n + ch - '0';
    }
    require(digits && decimals != 0 && decimals <= 7, "Invalid OSM precision");
    for (int i = std::max(decimals, 0); i < 7; ++i) n *= 10;
    require(n <= 10000000LL * limit, "Coordinate out of range");
    return neg ? -n : n;
}

static uint64_t identifier(string_view s) {
    // Also bounds the sparse directory to 128 MiB.
    uint64_t id = 0;
    for (char ch : s) {
        require(ch >= '0' && ch <= '9', "Malformed node ID");
        id = id * 10 + ch - '0';
        require(id < (1ULL << 35), "Unexpectedly large node ID");
    }
    require(id, "Missing node ID");
    return id;
}

struct Point { int32_t lat, lon; };

// Store only present nodes in an append-only vector. Reserving the row
// ceiling upfront prevents a second full vector during growth. At most
// 1.5 GiB of rows and 128 MiB of sparse offsets precede the tile pass.
class Nodes {
    struct Row { uint32_t low; Point point; };
    static constexpr uint32_t max_rows = 128u << 20;
    std::vector<Row> rows;
    std::vector<uint32_t> first;
    uint64_t last = 0;
    bool reading = false;

public:
    Nodes() {
        rows.reserve(max_rows);
        first.reserve(1u << 25);
    }
    void append(uint64_t id, Point p) {
        require(!reading && id > last, "Expected strictly ordered nodes before ways");
        require(rows.size() < max_rows, "Node count exceeds the supported working set");
        last = id;
        if (id / 1024 >= first.size()) first.resize(id / 1024 + 1, rows.size());
        rows.push_back({uint32_t(id % 1024), p});
        if (rows.size() % 10000000 == 0) std::cerr << rows.size() << " nodes\n";
    }
    Point lookup(uint64_t id) {
        if (!reading) {
            std::cerr << rows.size() << " nodes indexed\n";
            reading = true;
        }
        require(id <= last, "Missing referenced node");
        auto high = id / 1024;
        uint32_t lo = first[high], hi = high + 1 == first.size() ? rows.size() : first[high+1];
        while (lo < hi) {
            uint32_t mid = lo + (hi-lo)/2;
            const auto& found = rows[mid];
            if (found.low == id % 1024) return found.point;
            if (found.low < id % 1024) lo = mid + 1;
            else hi = mid;
        }
        throw std::runtime_error("Gap in road node references");
    }
};

static string_view road_type(string_view highway) {
    if (highway.size() > 5 && highway.substr(highway.size()-5) == "_link") highway.remove_suffix(5);
    if (highway == "motorway" || highway == "trunk") return "motorway";
    if (highway == "primary") return "primary";
    if (highway == "secondary" || highway == "tertiary") return "secondary";
    if (highway == "residential" || highway == "living_street" || highway == "road" ||
        highway == "unclassified") return "street";
    if (highway == "service" || highway == "track") return "service";
    return {};
}

// Expat has already checked UTF-8. Limit the escaped label to 64 UTF-16
// units before serialization so it also meets the browser's length bound.
static string label(string_view text) {
    int left = 64;
    string result;
    while (!text.empty()) {
        unsigned char ch = text.front();
        unsigned n = ch < 128 ? 1 : ch < 224 ? 2 : ch < 240 ? 3 : 4;
        auto part = text.substr(0, n);
        text.remove_prefix(n);
        if (ch < 32 || ch == 127 || (part >= "\u202a" && part <= "\u202e") ||
            (part >= "\u2066" && part <= "\u2069")) continue;
        left -= n == 4 ? 2 : 1;
        if (left < 0) break;
        if (ch == '"' || ch == '\\') result.push_back('\\');
        result += part;
    }
    return result;
}

static string feature(const string& prefix, const std::vector<Point>& line) {
    string out = prefix;
    for (auto p : line) {
        out += std::to_string(p.lat);
        out += ',';
        out += std::to_string(p.lon);
        out += ',';
    }
    out.back() = ']';
    out += ']';
    return out;
}

struct Record { int32_t r, c; uint32_t points, bytes; };

static unsigned partition_of(int r, int c) {
    return (r*65537u + c*137u) % buckets;
}

class Roads {
    Nodes nodes;
    std::array<std::ofstream, buckets> files;
    std::ofstream major;
    uint32_t ways = 0;
    std::vector<uint64_t> refs;
    string name, ref, highway;
    bool area = false, way = false;
    int depth = 0;

    void emit(const string& prefix, const std::vector<Point>& line) {
        auto json = feature(prefix, line);
        Point low = line.front(), high = low;
        for (auto p : line) {
            low.lat = std::min(low.lat, p.lat);
            low.lon = std::min(low.lon, p.lon);
            high.lat = std::max(high.lat, p.lat);
            high.lon = std::max(high.lon, p.lon);
        }
        for (int r = floor_div(low.lat, step); r <= floor_div(high.lat, step); ++r) {
            for (int c = floor_div(low.lon, step); c <= floor_div(high.lon, step); ++c) {
                auto& out = files[partition_of(r, c)];
                Record rec{r, c, uint32_t(line.size()), uint32_t(json.size())};
                out.write(reinterpret_cast<const char*>(&rec), sizeof(rec));
                out << json;
            }
        }
    }

    void finish_way() {
        auto type = road_type(highway);
        if (type.empty() || area || refs.size() < 2) return;
        string prefix = "[\"" + string(type) + "\",\"" + label(name.empty() ? ref : name) + "\",[";
        std::vector<Point> points;
        points.reserve(refs.size());
        for (auto id : refs) points.push_back(nodes.lookup(id));
        if (major.is_open() && (type == "motorway" || type == "primary"))
            major << feature(prefix, points) << '\n';
        // Share endpoints between adjacent chunks. Split a single long
        // segment linearly, preserving the same straight line on the map.
        std::vector<Point> chunk{points.front()};
        int span = 0;
        for (size_t i = 1; i < points.size(); ++i) {
            Point a = points[i-1], b = points[i];
            int64_t dy = int64_t(b.lat) - a.lat, dx = int64_t(b.lon) - a.lon;
            auto distance = std::max(std::abs(dy), std::abs(dx));
            int parts = std::max<int64_t>(1, (distance + step - 1)/step);
            int length = (distance + parts - 1) / parts;
            for (int j = 1; j <= parts; ++j) {
                if (span + length > step) {
                    emit(prefix, chunk);
                    chunk = {chunk.back()};
                    span = 0;
                }
                chunk.push_back({int32_t(a.lat + dy*j/parts), int32_t(a.lon + dx*j/parts)});
                span += length;
            }
        }
        emit(prefix, chunk);
        if (++ways % 1000000 == 0) std::cerr << ways << " roads\n";
    }

public:
    explicit Roads(const fs::path& tmp, bool write_major) {
        for (unsigned i = 0; i < buckets; ++i) files[i] = output(tmp/std::to_string(i));
        if (write_major) major = output(tmp/"major");
    }
    void start(string_view element, const char** attrs) {
        ++depth;
        require(depth <= 3 && (depth != 1 || element == "osm"), "Expected flat OSM XML");
        string_view id, lat, lon, key, value;
        for (; *attrs; attrs += 2) {
            string_view k = attrs[0];
            if (k == "id" || k == "ref") id = attrs[1];
            else if (k == "lat") lat = attrs[1];
            else if (k == "lon") lon = attrs[1];
            else if (k == "k") key = attrs[1];
            else if (k == "v") value = attrs[1];
            else require(k != "user" && k != "uid" && k != "changeset", "Remove contributor metadata");
        }
        if (depth == 2 && element == "node") nodes.append(identifier(id), {coordinate(lat, 90), coordinate(lon, 180)});
        if (depth == 2 && element == "way") {
            refs.clear();
            name.clear();
            ref.clear();
            highway.clear();
            area = false;
            way = true;
        }
        if (!way || depth != 3) return;
        if (element == "nd") {
            require(refs.size() < 250000, "Too many points per way");
            refs.push_back(identifier(id));
        } else if (element == "tag") {
            if (key == "highway") highway = value;
            if (key == "area") area = value == "yes";
            if (key == "name") name = value;
            if (key == "ref") ref = value;
        }
    }
    void end() {
        if (--depth == 1 && way) {
            finish_way();
            way = false;
        }
    }
    void finish() {
        require(ways, "No roads in input");
        if (major.is_open()) major.close();
        for (auto& stream : files) stream.close();
        std::cerr << ways << " roads partitioned\n";
    }
};

static void ingest(const fs::path& tmp, bool write_major) {
    std::unique_ptr<XML_ParserStruct, decltype(&XML_ParserFree)> xml(XML_ParserCreate(nullptr), XML_ParserFree);
    require(bool(xml), "XML parser unavailable");
    struct Reader {
        Roads roads;
        XML_Parser parser;
        std::exception_ptr error;
        void stop() {
            error = std::current_exception();
            XML_StopParser(parser, XML_FALSE);
        }
    } reader{Roads(tmp, write_major), xml.get(), nullptr};
    XML_SetUserData(xml.get(), &reader);
    XML_SetStartDoctypeDeclHandler(xml.get(), [](void* ctx, const char*, const char*, const char*, int) {
        static_cast<Reader*>(ctx)->stop();
    });
    XML_SetElementHandler(xml.get(), [](void* ctx, const char* name, const char** attrs) {
        auto& in = *static_cast<Reader*>(ctx);
        try { in.roads.start(name, attrs); } catch (...) { in.stop(); }
    }, [](void* ctx, const char*) {
        auto& in = *static_cast<Reader*>(ctx);
        try { in.roads.end(); } catch (...) { in.stop(); }
    });
    std::array<char, 262144> buffer;
    do {
        auto count = fread(buffer.data(), 1, buffer.size(), stdin);
        require(!ferror(stdin), "Input read error");
        if (XML_Parse(xml.get(), buffer.data(), int(count), feof(stdin)) == XML_STATUS_ERROR) {
            if (reader.error) std::rethrow_exception(reader.error);
            throw std::runtime_error("Invalid XML or forbidden DTD");
        }
    } while (!feof(stdin));
    reader.roads.finish();
}

static string entry(Cell cell, Position pos) {
    return "\"" + std::to_string(cell.first) + ":" + std::to_string(cell.second) +
        "\":[" + std::to_string(pos.first) + "," + std::to_string(pos.second) + "]";
}

struct Tile { string raw; unsigned points = 0, count = 0; };

static void assemble(const fs::path& tmp, const fs::path& partitions, const string& sha) {
    std::map<Cell,string> indexes;
    auto body = output(tmp/"body");
    std::vector<unsigned char> compressed(2 << 20);
    z_stream z{};
    require(deflateInit2(&z, 2, Z_DEFLATED, 31, 8, Z_DEFAULT_STRATEGY) == Z_OK, "gzip unavailable");
    struct Cleanup { z_stream* z; ~Cleanup() { deflateEnd(z); } } cleanup{&z};
    size_t total = 0;
    for (unsigned bucket = 0; bucket < buckets; ++bucket) {
        auto file = partitions/std::to_string(bucket);
        std::ifstream input(file, std::ios::binary);
        input.exceptions(std::ios::failbit | std::ios::badbit);
        std::map<Cell,Tile> tiles;
        size_t partition_bytes = 0;
        while (input.peek() != EOF) {
            Record rec;
            input.read(reinterpret_cast<char*>(&rec), sizeof(rec));
            // The checkpoint is a local scratch format, not a map. Reject
            // damaged record sizes before allocating or adding to totals.
            require(rec.r >= -4500 && rec.r <= 4500 && rec.c >= -9000 && rec.c <= 9000 &&
                    partition_of(rec.r, rec.c) == bucket, "Invalid checkpoint cell");
            require(rec.points >= 2 && rec.points <= 250000 &&
                    rec.bytes >= rec.points * 4 + 15 && rec.bytes <= rec.points * 24 + 320,
                    "Invalid checkpoint geometry");
            partition_bytes += rec.bytes;
            require(partition_bytes <= 256u<<20, "Partition exceeds memory budget");
            auto& tile = tiles[{rec.r,rec.c}];
            tile.points += rec.points;
            require(++tile.count <= 20000 && tile.points <= 250000 &&
                    tile.raw.size()+rec.bytes+2 <= 12u<<20, "Tile exceeds geometry limits");
            tile.raw += tile.count == 1 ? '[' : ',';
            auto start = tile.raw.size();
            tile.raw.resize(tile.raw.size()+rec.bytes);
            input.read(tile.raw.data()+start, rec.bytes);
            require(tile.raw[start] == '[' && tile.raw.back() == ']', "Broken checkpoint feature");
        }
        input.close();
        if (partitions == tmp) fs::remove(file);
        for (auto& [key,tile] : tiles) {
            tile.raw += ']';
            require(deflateReset(&z) == Z_OK, "Cannot reset gzip stream");
            z.next_in = reinterpret_cast<Bytef*>(tile.raw.data());
            z.avail_in = tile.raw.size();
            z.next_out = compressed.data();
            z.avail_out = compressed.size();
            require(deflate(&z, Z_FINISH) == Z_STREAM_END, "Compressed tile exceeds 2 MiB");
            auto& index = indexes[{floor_div(key.first,50), floor_div(key.second,50)}];
            if (!index.empty()) index += ',';
            index += entry(key, {body.tellp(), z.total_out});
            body.write(reinterpret_cast<char*>(compressed.data()), z.total_out);
            ++total;
        }
        if ((bucket+1)%32 == 0) std::cerr << bucket+1 << " partitions, " << total << " cells\n";
    }
    require(total, "Empty checkpoint");
    string root = "{\"version\":2,\"source\":\"OpenStreetMap\",\"sha256\":\"" + sha + "\",\"tiles\":{";
    for (const auto& [degree, index] : indexes) {
        require(index.size()+2 <= 200*1024, "Degree index exceeds 200 KiB");
        if (root.back() != '{') root += ',';
        root += entry(degree, {body.tellp(), index.size()+2});
        body << '{' << index << '}';
    }
    body.close();
    root += "}}";
    require(root.size() <= 4<<20, "Root exceeds 4 MiB");
    auto archive = output(tmp/"result");
    archive << "ABMAP2\n";
    for (unsigned shift = 0; shift < 32; shift += 8) archive.put(char(root.size() >> shift));
    std::ifstream payload(tmp/"body", std::ios::binary);
    archive << root << payload.rdbuf();
    require(uint64_t(archive.tellp()) == 11+root.size()+fs::file_size(tmp/"body"), "Incomplete output");
    archive.close();
    std::cerr << indexes.size() << " degree indexes, " << total << " cells\n";
}

int main(int argc, char** argv) try {
    bool partition = argc == 4 && string_view(argv[1]) == "--partition";
    bool pack = argc == 4 && string_view(argv[1]) == "--assemble";
    require(argc == 3 || partition || pack,
            "Usage: streets_country PBF_SHA256 OUTPUT.abmap < filtered.osm, "
            "--partition PBF_SHA256 NEW_DIRECTORY or --assemble DIRECTORY OUTPUT.abmap");
    fs::path source = pack ? argv[2] : "";
    string sha = pack ? "" : argv[argc-2];
    if (pack) {
        std::ifstream manifest(source/"source.sha");
        require(bool(manifest >> sha), "Missing checkpoint");
    }
    require(sha.size() == 64 && sha.find_first_not_of("abcdef0123456789") == string::npos, "Invalid PBF SHA-256");
    fs::path target = argv[argc-1];
    const char* major = pack ? nullptr : std::getenv("ABMAP_MAJOR_FILE");
    require(!fs::exists(target) && (!major || (!fs::exists(major) && target != major)), "Output already exists");
    string pattern = target.string()+".tmp-XXXXXX";
    require(mkdtemp(pattern.data()), "Cannot create temporary directory");
    struct Stage {
        fs::path path;
        ~Stage() { std::error_code ec; fs::remove_all(path, ec); }
    } stage{pattern};
    if (!pack) ingest(stage.path, major);
    if (partition) {
        auto manifest = output(stage.path/"source.sha");
        manifest << sha << '\n';
        manifest.close();
    } else {
        assemble(stage.path, pack ? source : stage.path, sha);
    }
    if (major) fs::rename(stage.path/"major", major);
    if (partition) fs::rename(stage.path, target);
    else fs::rename(stage.path/"result", target);
    return 0;
} catch (const std::exception& ex) {
    std::cerr << "streets_country: " << ex.what() << '\n';
    return 1;
}
