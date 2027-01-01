#include <algorithm>
#include <array>
#include <cmath>
#include <cstdint>
#include <cstdio>
#include <filesystem>
#include <iomanip>
#include <iostream>
#include <memory>
#include <numbers>
#include <sstream>
#include <stdexcept>
#include <string>
#include <utility>
#include <vector>

#include <jpeglib.h>
#include <pango/pangocairo.h>

namespace {
using Color = std::uint32_t;

struct Box {
    double x, y, w, h;

    Box inset(double horizontal, double vertical) const {
        return {x + horizontal, y + vertical, w - 2 * horizontal, h - 2 * vertical};
    }
    double right() const { return x + w; }
    double bottom() const { return y + h; }
};

struct Palette {
    Color surface, field, ink, accent, accentInk, trim;
};

constexpr std::array<Palette, 10> palettes{{
    {0xe1e7e6, 0xf9fbfa, 0x112523, 0x075652, 0xffffff, 0x96b0ad},
    {0xf1ddad, 0xfff7df, 0x242214, 0x3d361f, 0xffedaf, 0xb6a17b},
    {0x203148, 0x162338, 0xf5f5ee, 0xe0b751, 0x231b0b, 0x597190},
    {0xe8d9d2, 0xfff5ef, 0x381e28, 0x80304c, 0xffffff, 0xb9959c},
    {0x233c2b, 0x172a20, 0xf2f8e8, 0xb4d485, 0x1a2c16, 0x587a60},
    {0xdad4eb, 0xf9f4ff, 0x29213b, 0x503180, 0xfffff8, 0x9e8db1},
    {0xf1d6a2, 0xffedc8, 0x322419, 0x7c3021, 0xfff7dc, 0xc08d66},
    {0x273134, 0x161c1d, 0xfff5e2, 0xf38b5b, 0x26180f, 0x6c7574},
    {0xcadfe8, 0xebf7fa, 0x102935, 0x17587a, 0xf9ffff, 0x789da8},
    {0xcfc8b8, 0xf5f1e6, 0x333832, 0x475039, 0xfffbf0, 0xa1a08c},
}};

constexpr std::array<Palette, 4> slats{{
    {0, 0x1a2730, 0xfff4dc, 0xffbb5c, 0x282013, 0x68717b},
    {0, 0x262443, 0xffeffc, 0xd1a5ff, 0x20083a, 0x666184},
    {0, 0x2e251c, 0xfff0d6, 0xf9a574, 0x30190d, 0x846d59},
    {0, 0x123532, 0xe7fffa, 0x9fd5bb, 0x172d25, 0x547b6d},
}};

struct Row {
    std::string label, amount;
};

struct Fixture {
    std::string file, family;
    int width, height, palette;
    std::string labelFont, amountFont;
    int fontStyle;
    double degrees, shear;
    int quality;
    std::string display;
    bool currency;
    std::string title, subtitle, condition, footer, legibility;
    std::vector<Row> rows;
};

Fixture decode(const std::string& line) {
    std::vector<std::string> fields;
    std::istringstream stream(line);
    for (std::string field; std::getline(stream, field, '\t');) fields.push_back(std::move(field));
    if (fields.size() < 19) throw std::runtime_error("missing fixture fields");
    const int rows = std::stoi(fields[18]);
    if (rows < 2 || rows > 5 || fields.size() != static_cast<std::size_t>(19 + rows * 2)) {
        throw std::runtime_error("invalid fixture row count");
    }
    Fixture item{fields[0], fields[1], std::stoi(fields[2]), std::stoi(fields[3]), std::stoi(fields[4]),
        fields[5], fields[6], std::stoi(fields[7]), std::stod(fields[8]), std::stod(fields[9]),
        std::stoi(fields[10]), fields[11], fields[12] == "1", fields[13], fields[14], fields[15],
        fields[16], fields[17], {}};
    for (int row = 0; row < rows; row++) item.rows.push_back({fields[19 + row * 2], fields[20 + row * 2]});
    return item;
}

double channel(Color color, int offset) {
    return ((color >> offset) & 0xff) / 255.0;
}

double luminance(Color color) {
    const auto linear = [](double value) {
        return value <= .04045 ? value / 12.92 : std::pow((value + .055) / 1.055, 2.4);
    };
    return .2126 * linear(channel(color, 16)) + .7152 * linear(channel(color, 8)) + .0722 * linear(channel(color, 0));
}

double contrast(Color ink, Color field) {
    const auto [low, high] = std::minmax({luminance(ink), luminance(field)});
    return (high + .05) / (low + .05);
}

Color mix(Color first, Color second, double fraction) {
    Color color = 0;
    for (int bit : {0, 8, 16}) {
        color |= static_cast<Color>(std::lerp(channel(first, bit), channel(second, bit), fraction) * 255 + .5) << bit;
    }
    return color;
}

Box envelope(Box first, Box second) {
    const double x = std::min(first.x, second.x);
    const double y = std::min(first.y, second.y);
    return {x, y, std::max(first.right(), second.right()) - x, std::max(first.bottom(), second.bottom()) - y};
}

enum class Align { left, center, right };

struct Ink {
    Box pixel;
    double lineHeight, ratio;
};

struct MeasuredRow {
    Ink label, amount;
};

class Board {
    cairo_t* const cr;
    const Fixture& item;
    const Palette palette;
    std::vector<Box> occupied;
    std::vector<MeasuredRow> measured;
    double hintHeight = 0;

    void color(Color value) {
        cairo_set_source_rgb(cr, channel(value, 16), channel(value, 8), channel(value, 0));
    }

    void rect(Box box, Color fill, double radius = 0) {
        if (box.w < 0 || box.h < 0) throw std::runtime_error("negative rectangle");
        radius = std::min({radius, box.w / 2, box.h / 2});
        if (radius == 0) {
            cairo_rectangle(cr, box.x, box.y, box.w, box.h);
        } else {
            constexpr double turn = std::numbers::pi / 2;
            cairo_new_sub_path(cr);
            cairo_arc(cr, box.right() - radius, box.y + radius, radius, -turn, 0);
            cairo_arc(cr, box.right() - radius, box.bottom() - radius, radius, 0, turn);
            cairo_arc(cr, box.x + radius, box.bottom() - radius, radius, turn, 2 * turn);
            cairo_arc(cr, box.x + radius, box.y + radius, radius, 2 * turn, 3 * turn);
            cairo_close_path(cr);
        }
        color(fill);
        cairo_fill(cr);
    }

    void dot(double x, double y, double radius, Color fill) {
        cairo_arc(cr, x, y, radius, 0, 2 * std::numbers::pi);
        color(fill);
        cairo_fill(cr);
    }

    void fastener(double x, double y, Color metal, Color cut) {
        dot(x, y, 4.5, metal);
        rect({x - 2.5, y - .7, 5, 1.4}, cut);
    }

    Box transformed(Box box) const {
        std::array<std::pair<double, double>, 4> corners{{
            {box.x, box.y}, {box.right(), box.y}, {box.x, box.bottom()}, {box.right(), box.bottom()},
        }};
        Box visible{};
        bool first = true;
        for (auto [x, y] : corners) {
            cairo_user_to_device(cr, &x, &y);
            const Box point{x, y, 0, 0};
            visible = first ? point : envelope(visible, point);
            first = false;
        }
        const double x = std::floor(visible.x);
        const double y = std::floor(visible.y);
        return {x, y, std::ceil(visible.right()) - x, std::ceil(visible.bottom()) - y};
    }

    Ink checkInk(Box bound, double lineHeight, double ratio) {
        const Box pixels = transformed(bound);
        if (pixels.x < 2 || pixels.y < 2 || pixels.right() > item.width - 2 || pixels.bottom() > item.height - 2) {
            throw std::runtime_error("text reaches the image edge");
        }
        for (const Box other : occupied) {
            if (bound.x < other.right() && bound.right() > other.x && bound.y < other.bottom() && bound.bottom() > other.y) {
                throw std::runtime_error("overlapping text ink boxes");
            }
        }
        occupied.push_back(bound);
        // Measure a single line along the transformed glyph ascender axis. An
        // axis-aligned image box can look tall merely because of camera tilt.
        double x = 0;
        cairo_user_to_device_distance(cr, &x, &lineHeight);
        return {pixels, std::hypot(x, lineHeight), ratio};
    }

    Ink text(Box slot, const std::string& value, const std::string& family, double requestedSize,
        Color ink, Color ground, Align alignment, PangoWeight weight = PANGO_WEIGHT_BOLD,
        bool wrap = false, bool italic = false, double tracking = 0) {
        if (value.empty() || slot.w <= 0 || slot.h <= 0) throw std::runtime_error("empty text slot");
        std::unique_ptr<PangoLayout, decltype(&g_object_unref)> layout(pango_cairo_create_layout(cr), g_object_unref);
        std::unique_ptr<PangoFontDescription, decltype(&pango_font_description_free)> face(pango_font_description_new(), pango_font_description_free);
        pango_font_description_set_family(face.get(), family.c_str());
        pango_font_description_set_weight(face.get(), weight);
        pango_font_description_set_style(face.get(), italic ? PANGO_STYLE_ITALIC : PANGO_STYLE_NORMAL);
        pango_layout_set_text(layout.get(), value.c_str(), -1);
        if (wrap) {
            pango_layout_set_width(layout.get(), static_cast<int>(slot.w * PANGO_SCALE));
            pango_layout_set_wrap(layout.get(), PANGO_WRAP_WORD);
            pango_layout_set_alignment(layout.get(), alignment == Align::center ? PANGO_ALIGN_CENTER : alignment == Align::right ? PANGO_ALIGN_RIGHT : PANGO_ALIGN_LEFT);
        }
        PangoRectangle ext{};
        double size = requestedSize;
        for (;;) {
            pango_font_description_set_absolute_size(face.get(), size * PANGO_SCALE);
            pango_layout_set_font_description(layout.get(), face.get());
            if (tracking != 0) {
                std::unique_ptr<PangoAttrList, decltype(&pango_attr_list_unref)> attrs(pango_attr_list_new(), pango_attr_list_unref);
                pango_attr_list_insert(attrs.get(), pango_attr_letter_spacing_new(static_cast<int>(size * tracking * PANGO_SCALE)));
                pango_layout_set_attributes(layout.get(), attrs.get());
            }
            pango_layout_get_pixel_extents(layout.get(), &ext, nullptr);
            if (ext.width <= slot.w && ext.height <= slot.h) break;
            const double resize = std::min(slot.w / std::max(1, ext.width), slot.h / std::max(1, ext.height));
            size *= std::min(.94, resize * .98);
            if (size < 10) throw std::runtime_error("text cannot fit: " + value);
        }
        if (ext.width == 0 || ext.height == 0 || pango_layout_get_unknown_glyphs_count(layout.get()) != 0) {
            throw std::runtime_error("missing glyph ink: " + value);
        }
        double height = ext.height;
        for (auto* line = pango_layout_get_lines_readonly(layout.get()); line; line = line->next) {
            PangoRectangle lineInk{};
            pango_layout_line_get_pixel_extents(static_cast<PangoLayoutLine*>(line->data), &lineInk, nullptr);
            if (lineInk.height > 0) height = std::min(height, static_cast<double>(lineInk.height));
        }
        const double offset = alignment == Align::left ? 0 : alignment == Align::center ? (slot.w - ext.width) / 2 : slot.w - ext.width;
        const Box visible{slot.x + offset, slot.y + (slot.h - ext.height) / 2, static_cast<double>(ext.width), static_cast<double>(ext.height)};
        cairo_move_to(cr, visible.x - ext.x, visible.y - ext.y);
        color(ink);
        pango_cairo_show_layout(cr, layout.get());
        return checkInk(visible, height, contrast(ink, ground));
    }

    Ink label(Box slot, const Row& row, Color ink, Color ground, Align alignment, bool wrap, double size) {
        const auto weight = item.fontStyle == 3 ? PANGO_WEIGHT_SEMIBOLD : PANGO_WEIGHT_BOLD;
        const double spacing = item.fontStyle == 2 ? .051 : 0;
        return text(slot, row.label, item.labelFont, size, ink, ground, alignment, weight, wrap, item.fontStyle == 1, spacing);
    }

    double segmentStringWidth(const std::string& value, bool matrix) const {
        double width = 0;
        for (const char ch : value) width += (ch == ',' || ch == '.') ? 18 : matrix ? 40 : 47;
        return width - 5;
    }

    void segmentDigit(int digit, double x, double y, double scale, Color lit, Color dark) {
        constexpr std::array<unsigned, 10> mask{0x3f, 0x06, 0x5b, 0x4f, 0x66, 0x6d, 0x7d, 0x07, 0x7f, 0x6f};
        constexpr std::array<Box, 7> segments{{
            {5., 0., 30., 7.}, {33., 5., 7., 26.}, {33., 35., 7., 26.},
            {5., 59., 30., 7.}, {0., 35., 7., 26.}, {0., 5., 7., 26.}, {5., 29.5, 30., 7.},
        }};
        for (std::size_t i = 0; i < segments.size(); i++) {
            const Box part = segments[i];
            const bool on = (mask.at(digit) & (1u << i)) != 0;
            rect({x + part.x * scale, y + part.y * scale, part.w * scale, part.h * scale}, on ? lit : dark, 2.35 * scale);
        }
    }

    void matrixDigit(int digit, double x, double y, double scale, Color lit, Color dark) {
        constexpr std::array<std::array<unsigned, 7>, 10> glyphs{{
            {14, 17, 19, 21, 25, 17, 14}, {4, 12, 4, 4, 4, 4, 14}, {14, 17, 1, 2, 4, 8, 31},
            {30, 1, 1, 14, 1, 1, 30}, {2, 6, 10, 18, 31, 2, 2}, {31, 16, 16, 30, 1, 1, 30},
            {14, 16, 16, 30, 17, 17, 14}, {31, 1, 2, 4, 8, 8, 8}, {14, 17, 17, 14, 17, 17, 14},
            {14, 17, 17, 15, 1, 1, 14},
        }};
        for (int row = 0; row < 7; row++) {
            for (int col = 0; col < 5; col++) {
                const bool on = (glyphs.at(digit).at(row) & (1u << (4 - col))) != 0;
                dot(x + (4 + col * 7) * scale, y + (4 + row * 9.6) * scale, 2.9 * scale, on ? lit : dark);
            }
        }
    }

    Ink electronic(Box slot, const std::string& value, Color ink, Color ground, Align alignment, bool matrix) {
        const double width = segmentStringWidth(value, matrix);
        double scale = std::min(slot.w / width, slot.h / 73);
        if (item.legibility == "stress") scale *= .91;
        const double offset = alignment == Align::left ? 0 : alignment == Align::center ? (slot.w - width * scale) / 2 : slot.w - width * scale;
        double x = slot.x + offset;
        const double y = slot.y + (slot.h - 68 * scale) / 2;
        const Color unlit = mix(ground, ink, matrix ? .08 : .11);
        const Box bounds{x, y, width * scale, 73 * scale};
        for (const char ch : value) {
            if (ch >= '0' && ch <= '9') {
                if (matrix) matrixDigit(ch - '0', x, y, scale, ink, unlit);
                else segmentDigit(ch - '0', x, y, scale, ink, unlit);
                x += (matrix ? 40 : 47) * scale;
            } else {
                dot(x + 6 * scale, y + 61 * scale, 4.2 * scale, ink);
                if (ch == ',') rect({x + 2.5 * scale, y + 62 * scale, 5 * scale, 7.5 * scale}, ink, 1.6 * scale);
                x += 18 * scale;
            }
        }
        return checkInk(bounds, 66 * scale, contrast(ink, ground));
    }

    Ink price(Box slot, const Row& row, Color ink, Color ground, Align alignment, double size) {
        const auto& value = row.amount;
        const bool numeric = value.find_first_not_of("0123456789,.") == std::string::npos;
        if (numeric && (item.display == "segments" || item.display == "dots")) {
            return electronic(slot, value, ink, ground, alignment, item.display == "dots");
        }
        if (numeric && item.display == "raised" && value.size() == 5) {
            const double mark = std::min(slot.w * .17, slot.h * .48);
            const double body = slot.w - mark;
            const Ink main = text({slot.x, slot.y, body, slot.h}, value.substr(0, 4), item.amountFont, size, ink, ground, Align::right, PANGO_WEIGHT_HEAVY);
            const Ink digit = text({slot.x + body + 2, slot.y + slot.h * .12, mark - 2, slot.h * .43}, value.substr(4), item.amountFont, size * .55, ink, ground, Align::left, PANGO_WEIGHT_HEAVY);
            return {envelope(main.pixel, digit.pixel), std::min(main.lineHeight, digit.lineHeight), main.ratio};
        }
        const std::string printed = item.currency && numeric ? "R$ " + value : value;
        return text(slot, printed, item.amountFont, size, ink, ground, alignment, PANGO_WEIGHT_HEAVY);
    }

    Box heading(Box frame, const Palette& theme, Align align, bool accentBackground = true) {
        const double h = std::clamp(frame.h * .19, 88., 172.);
        const Box header{frame.x, frame.y, frame.w, h};
        const Color ground = accentBackground ? theme.accent : theme.field;
        const Color foreground = accentBackground ? theme.accentInk : theme.ink;
        rect(header, ground, 6);
        const double subtitleHeight = item.subtitle.empty() ? 0 : h * .31;
        text({header.x + 17, header.y + 9, header.w - 34, h - 18 - subtitleHeight}, item.title, item.labelFont, std::min(62., h * .64), foreground, ground, align, PANGO_WEIGHT_HEAVY);
        if (subtitleHeight) {
            text({header.x + 17, header.bottom() - subtitleHeight - 4, header.w - 34, subtitleHeight}, item.subtitle, "Fira Sans", 26, foreground, ground, align, PANGO_WEIGHT_MEDIUM, false, false, .065);
        }
        const double hint = condition({frame.x, header.bottom() + 9, frame.w, frame.h}, theme);
        return {frame.x, header.bottom() + 17 + hint, frame.w, frame.h - h - 17 - hint};
    }

    double condition(Box frame, const Palette& theme) {
        if (item.condition.empty()) return 0;
        const double h = std::clamp(frame.h * .06, 34., 57.);
        const Box band{frame.x, frame.y, frame.w, h};
        rect(band, theme.field, 5);
        rect({band.x, band.y, 5, h}, theme.accent);
        rect({band.right() - 5, band.y, 5, h}, theme.accent);
        hintHeight = text(band.inset(12, 4), item.condition, "Fira Sans Condensed", 33, theme.ink, theme.field, Align::center, PANGO_WEIGHT_HEAVY).lineHeight;
        return h + 8;
    }

    Box footer(Box frame, const Palette& theme, Align align) {
        if (item.footer.empty()) return frame;
        const double height = std::clamp(frame.h * .075, 32., 46.);
        const Box note{frame.x, frame.bottom() - height, frame.w, height};
        rect(note, theme.field, 4);
        text(note.inset(10, 4), item.footer, "Fira Sans Condensed", 24, theme.ink, theme.field, align);
        return {frame.x, frame.y, frame.w, frame.h - height - 10};
    }

    std::vector<Box> rows(Box frame, double gap) const {
        std::vector<Box> result;
        const double height = (frame.h - gap * (item.rows.size() - 1)) / item.rows.size();
        for (std::size_t i = 0; i < item.rows.size(); i++) {
            result.push_back({frame.x, frame.y + i * (height + gap), frame.w, height});
        }
        return result;
    }

    void sideBySide(Box cell, const Row& row, const Palette& theme, double labelFraction,
        double pad, bool wrap = false, Color amountInk = 0, Align alignment = Align::right) {
        const Box inside = cell.inset(pad, std::min(10., cell.h * .11));
        const double division = inside.w * labelFraction;
        const Box left{inside.x, inside.y, division - 8, inside.h};
        const Box right{inside.x + division + 8, inside.y, inside.w - division - 8, inside.h};
        const double sizeModifier = item.legibility == "stress" ? .82 : 1;
        const Ink name = label(left, row, theme.ink, theme.field, Align::left, wrap, std::clamp(cell.h * .57, 26., 74.) * sizeModifier);
        const Ink value = price(right, row, amountInk ? amountInk : theme.ink, theme.field, alignment, std::clamp(cell.h * .86, 46., 134.) * sizeModifier);
        measured.push_back({name, value});
    }

    void stacked(Box cell, const Row& row, const Palette& theme, bool inverted, double inset) {
        const Box inside = cell.inset(inset, std::min(12., cell.h * .08));
        const double labelHeight = inside.h * .39;
        const Box upper = inverted ? Box{inside.x, inside.bottom() - labelHeight, inside.w, labelHeight} : Box{inside.x, inside.y, inside.w, labelHeight};
        const Box lower = inverted ? Box{inside.x, inside.y, inside.w, inside.h - labelHeight - 5} : Box{inside.x, inside.y + labelHeight + 5, inside.w, inside.h - labelHeight - 5};
        const double sizeModifier = item.legibility == "stress" ? .87 : 1;
        const Ink name = label(upper, row, theme.ink, theme.field, Align::center, true, std::min(63., labelHeight * .63) * sizeModifier);
        const Ink value = price(lower, row, theme.ink, theme.field, Align::center, std::min(112., lower.h * .88) * sizeModifier);
        measured.push_back({name, value});
    }

    void tower(Box panel) {
        rect(panel, 0x333c43, 22);
        rect(panel.inset(9, 9), 0x141b21, 15);
        rect({panel.x + 22, panel.y + 19, 8, panel.h - 38}, 0x66717a, 3);
        rect({panel.right() - 30, panel.y + 19, 8, panel.h - 38}, 0x66717a, 3);
        Box content = footer(heading(panel.inset(44, 31), palette, Align::center), palette, Align::center);
        const auto cells = rows(content, 11);
        for (std::size_t i = 0; i < cells.size(); i++) {
            const Box cell = cells[i];
            const Palette theme = slats[(i * 3 + item.palette) % slats.size()];
            rect(cell, theme.field, 8);
            rect({cell.x, cell.y + 6, 7, cell.h - 12}, theme.accent, 2);
            sideBySide(cell, item.rows[i], theme, .56, 24, true, theme.accent);
        }
        for (double x : {panel.x + 26, panel.right() - 26}) {
            for (double y : {panel.y + 35, panel.y + panel.h / 2, panel.bottom() - 35}) fastener(x, y, 0xc5c7c9, 0x525d62);
        }
    }

    void fascia(Box panel) {
        rect(panel, palette.trim, 11);
        rect(panel.inset(5, 5), palette.surface, 8);
        Box content = footer(heading(panel.inset(20, 16), palette, Align::left), palette, Align::right);
        const double gap = 6;
        const double width = (content.w - gap * (item.rows.size() - 1)) / item.rows.size();
        for (std::size_t i = 0; i < item.rows.size(); i++) {
            Box cell{content.x + (width + gap) * i, content.y, width, content.h};
            rect(cell, palette.trim, 7);
            rect(cell.inset(3, 3), palette.field, 6);
            rect({cell.x + 8, cell.bottom() - 13, cell.w - 16, 5}, slats[(i + item.palette) % slats.size()].accent, 2);
            stacked(cell.inset(4, 9), item.rows[i], palette, false, 9);
        }
    }

    void menu(Box panel) {
        rect(panel, palette.accent, 20);
        rect(panel.inset(7, 7), palette.surface, 16);
        Box content = footer(heading(panel.inset(23, 22), palette, Align::left, false), palette, Align::left);
        const auto cells = rows(content, 4);
        for (std::size_t i = 0; i < cells.size(); i++) {
            const Box cell = cells[i];
            auto theme = palette;
            if (i % 2 == 1) theme.field = mix(theme.field, theme.surface, .60);
            rect(cell, theme.field, 4);
            rect({cell.x + cell.w * .58, cell.y + 9, 2, cell.h - 18}, theme.trim);
            sideBySide(cell, item.rows[i], theme, .58, 31, false, 0, Align::center);
        }
    }

    void lane(Box panel) {
        rect(panel, palette.accent, 22);
        const Box outside = panel.inset(9, 9);
        rect(outside, palette.surface, 17);
        rect({outside.x + 8, outside.y + 9, 12, outside.h - 18}, palette.trim, 4);
        const Box frame{outside.x + 37, outside.y + 23, outside.w - 62, outside.h - 46};
        Box content = footer(heading(frame, palette, Align::center), palette, Align::center);
        const auto cells = rows(content, 8);
        for (std::size_t i = 0; i < cells.size(); i++) {
            const Box cell = cells[i];
            const double split = cell.w * .55;
            const Box left{cell.x, cell.y, split, cell.h};
            const Box right{cell.x + split + 8, cell.y, cell.w - split - 8, cell.h};
            rect(left, palette.field, 4);
            rect(right, palette.accent, 4);
            const Ink name = label(left.inset(16, 7), item.rows[i], palette.ink, palette.field, Align::left, false, std::min(58., left.h * .69));
            const Ink amount = price(right.inset(13, 5), item.rows[i], palette.accentInk, palette.accent, Align::center, std::min(122., right.h * .91));
            measured.push_back({name, amount});
        }
    }

    void poster(Box panel) {
        rect(panel, palette.trim, 4);
        const Box paper = panel.inset(5, 5);
        rect(paper, palette.field, 3);
        rect({paper.x + 17, paper.y + 17, paper.w - 34, 5}, palette.accent);
        rect({paper.x + 17, paper.bottom() - 22, paper.w - 34, 5}, palette.accent);
        Box content = footer(heading(paper.inset(35, 36), palette, Align::center, false), palette, Align::center);
        const auto cells = rows(content, 9);
        for (std::size_t i = 0; i < cells.size(); i++) {
            const Box cell = cells[i];
            const double split = cell.w * .57;
            const Box right{cell.x + split, cell.y + 3, cell.w - split, cell.h - 6};
            rect(right, palette.accent, std::min(36., cell.h * .37));
            if (i != 0) rect({cell.x + 7, cell.y - 5, split - 26, 2}, palette.trim);
            const Ink name = label({cell.x + 10, cell.y + 5, split - 24, cell.h - 10}, item.rows[i], palette.ink, palette.field, Align::left, true, std::clamp(cell.h * .54, 29., 75.));
            const Ink amount = price(right.inset(19, 6), item.rows[i], palette.accentInk, palette.accent, Align::center, std::min(135., right.h * .8));
            measured.push_back({name, amount});
        }
    }

    void pump(Box panel) {
        constexpr Color bezel = 0x35404b;
        rect(panel, bezel, 32);
        rect(panel.inset(11, 11), 0xbac2c5, 25);
        const Box face = panel.inset(34, 34);
        rect(face, palette.surface, 14);
        Box content = footer(heading(face.inset(15, 18), palette, Align::left, false), palette, Align::left);
        const auto cells = rows(content, 8);
        constexpr Color displayGround = 0x131f22;
        constexpr std::array<Color, 4> lit{0xd0f683, 0xffcf72, 0xff987d, 0xa2e8f3};
        for (std::size_t i = 0; i < cells.size(); i++) {
            const Box cell = cells[i];
            const double split = cell.w * .53;
            const Box labelSlot{cell.x + 12, cell.y + 9, split - 22, cell.h - 18};
            const Box screen{cell.x + split, cell.y + 6, cell.w - split - 8, cell.h - 12};
            rect(cell, palette.field, 11);
            rect(screen, bezel, 8);
            rect(screen.inset(5, 5), displayGround, 6);
            const Ink name = label(labelSlot, item.rows[i], palette.ink, palette.field, Align::left, true, std::clamp(cell.h * .48, 27., 64.));
            const Ink amount = price(screen.inset(18, 9), item.rows[i], lit[item.palette % lit.size()], displayGround, Align::center, std::min(96., cell.h * .7));
            measured.push_back({name, amount});
        }
        for (double x : {panel.x + 23, panel.right() - 23}) {
            for (double y : {panel.y + 26, panel.bottom() - 26}) fastener(x, y, 0x566067, 0xb7bdbf);
        }
    }

    void receipt(Box panel) {
        constexpr Palette ticket{0xe4e1d6, 0xfbfaef, 0x212624, 0x333b36, 0xfffbec, 0x8f9488};
        rect(panel, ticket.field, 4);
        for (double x = panel.x + 12; x < panel.right() - 6; x += 16) {
            dot(x, panel.y + 3, 3.5, ticket.surface);
            dot(x, panel.bottom() - 3, 3.5, ticket.surface);
        }
        const Box frame = panel.inset(39, 41);
        rect({frame.x, frame.y, frame.w, 3}, ticket.trim);
        Box content = footer(heading(frame.inset(0, 12), ticket, Align::center, false), ticket, Align::left);
        const auto cells = rows(content, 8);
        for (std::size_t i = 0; i < cells.size(); i++) {
            const Box cell = cells[i];
            for (double x = cell.x + 2; x < cell.right() - 6; x += 11) {
                rect({x, cell.y, 5, 1.5}, ticket.trim);
            }
            sideBySide(cell, item.rows[i], ticket, .63, 9, true);
        }
        for (double x = content.x; x < content.right() - 5; x += 10) rect({x, content.bottom() + 1, 5, 2}, ticket.trim);
    }

    void chalk(Box panel) {
        constexpr std::array<Color, 5> chalkboard{0x223b30, 0x303633, 0x29363c, 0x383039, 0x33362a};
        const Color ground = chalkboard[item.palette % chalkboard.size()];
        const Palette slate{ground, ground, 0xf7f0dc, 0xeac18e, 0x2d251d, 0x8a8e7e};
        rect(panel, 0x7f5e44, 13);
        rect(panel.inset(7, 7), 0xb4926a, 9);
        rect(panel.inset(15, 15), ground, 7);
        const Box frame = panel.inset(39, 32);
        const Box content = footer(heading(frame, slate, Align::center, false), slate, Align::center);
        const auto cells = rows(content, 11);
        for (std::size_t i = 0; i < cells.size(); i++) {
            const Box cell = cells[i];
            const Box line = cell.inset(12, 3);
            rect({line.x, line.y, line.w, 1.5}, slate.trim);
            dot(line.x + 5, line.y + 8, 2.5, slate.accent);
            dot(line.right() - 5, line.y + 8, 2.5, slate.accent);
            sideBySide(line, item.rows[i], slate, .53, 22, true, slate.accent);
        }
    }

    void mosaic(Box panel) {
        rect(panel, palette.trim, 7);
        rect(panel.inset(5, 5), palette.surface, 4);
        Box content = footer(heading(panel.inset(19, 18), palette, Align::left), palette, Align::left);
        const std::size_t topCount = item.rows.size() == 2 ? 1 : 2;
        const std::size_t bottomCount = item.rows.size() - topCount;
        const double gap = 9;
        const double topH = (content.h - gap) * (item.palette % 2 == 0 ? .54 : .46);
        const double bottomH = content.h - topH - gap;
        for (std::size_t i = 0; i < item.rows.size(); i++) {
            const bool top = i < topCount;
            const double count = top ? topCount : bottomCount;
            const double width = (content.w - gap * (count - 1)) / count;
            const Box cell{content.x + (top ? i : i - topCount) * (width + gap),
                top ? content.y : content.y + topH + gap, width, top ? topH : bottomH};
            const auto theme = i % 2 == 0 ? palette : slats[(i + item.palette) % slats.size()];
            rect(cell, theme.field, 9);
            rect({cell.x + 8, cell.y + 8, 6, cell.h - 16}, theme.accent, 2);
            if (count == 1) sideBySide(cell, item.rows[i], theme, .54, 30, true, 0, Align::center);
            else stacked(cell.inset(9, 1), item.rows[i], theme, false, 12);
        }
    }

    void blade(Box panel) {
        rect(panel, palette.accent, 22);
        rect(panel.inset(10, 10), palette.surface, 16);
        const Box frame = panel.inset(29, 24);
        Box content = footer(heading(frame, palette, Align::center), palette, Align::center);
        const auto cells = rows(content, 8);
        for (std::size_t i = 0; i < cells.size(); i++) {
            const Box cell = cells[i];
            const double shift = 27;
            const double x = i % 2 == 0 ? cell.x + shift : cell.x;
            const Box slab{x, cell.y, cell.w - shift, cell.h};
            rect(slab, palette.field, 13);
            const Box rail{i % 2 == 0 ? slab.x + 6 : slab.right() - 13, slab.y + 8, 7, slab.h - 16};
            rect(rail, palette.accent, 3);
            const bool reversed = (i + item.palette) % 2 == 1;
            const double labelWidth = slab.w * .51;
            const double valueWidth = slab.w - labelWidth - 46;
            const Box labelSlot{reversed ? slab.right() - labelWidth - 15 : slab.x + 15, slab.y + 8, labelWidth, slab.h - 16};
            const Box amountSlot{reversed ? slab.x + 15 : slab.right() - valueWidth - 15, slab.y + 8, valueWidth, slab.h - 16};
            const Ink name = label(labelSlot, item.rows[i], palette.ink, palette.field, reversed ? Align::right : Align::left, true, std::min(68., slab.h * .63));
            const Ink amount = price(amountSlot, item.rows[i], palette.ink, palette.field, Align::center, std::min(132., slab.h * .86));
            measured.push_back({name, amount});
        }
    }

    void marquee(Box panel) {
        constexpr Palette led{0x2a3034, 0x111a1c, 0xffda85, 0x414b50, 0xfff4cf, 0x697678};
        rect(panel, led.trim, 12);
        rect(panel.inset(5, 5), led.surface, 9);
        Box content = footer(heading(panel.inset(19, 17), led, Align::center), led, Align::center);
        const double gap = 11;
        const double width = (content.w - gap * (item.rows.size() - 1)) / item.rows.size();
        for (std::size_t i = 0; i < item.rows.size(); i++) {
            const Box cell{content.x + (width + gap) * i, content.y, width, content.h};
            const double captionHeight = cell.h * .34;
            const Box screen{cell.x, cell.y, cell.w, cell.h - captionHeight - 4};
            const Box shelf{cell.x, cell.bottom() - captionHeight, cell.w, captionHeight};
            rect(screen, led.field, 7);
            rect(shelf, palette.field, 3);
            const Ink name = label(shelf.inset(5, 5), item.rows[i], palette.ink, palette.field, Align::center, true, std::min(48., captionHeight * .48));
            const Ink amount = price(screen.inset(8, 8), item.rows[i], led.ink, led.field, Align::center, std::min(105., screen.h * .72));
            measured.push_back({name, amount});
        }
    }

    void totem(Box panel) {
        rect(panel, palette.trim, 15);
        rect(panel.inset(4, 4), palette.surface, 11);
        const Box full = panel.inset(19, 19);
        const double headerWidth = full.w * (.27 + .025 * (item.palette % 3));
        const Box sidebar{full.x, full.y, headerWidth, full.h};
        rect(sidebar, palette.accent, 10);
        const double titleHeight = sidebar.h * .40;
        text({sidebar.x + 12, sidebar.y + 19, sidebar.w - 24, titleHeight}, item.title, item.labelFont, 59, palette.accentInk, palette.accent, Align::left, PANGO_WEIGHT_HEAVY, true);
        if (!item.subtitle.empty()) {
            text({sidebar.x + 12, sidebar.y + titleHeight + 29, sidebar.w - 24, 42}, item.subtitle, "Fira Sans Condensed", 25, palette.accentInk, palette.accent, Align::left);
        }
        rect({sidebar.x + 12, sidebar.bottom() - 17, sidebar.w - 24, 3}, palette.accentInk);
        Box content{sidebar.right() + 8, full.y, full.w - sidebar.w - 8, full.h};
        const double hint = condition(content, palette);
        content = footer({content.x, content.y + hint, content.w, content.h - hint}, palette, Align::center);
        const auto cells = rows(content, 7);
        for (std::size_t i = 0; i < cells.size(); i++) {
            const Box cell = cells[i];
            rect(cell, palette.field, 7);
            rect({cell.x, cell.bottom() - 3, cell.w, 3}, palette.trim);
            sideBySide(cell, item.rows[i], palette, .53, 10, true, 0, Align::center);
        }
    }

public:
    Board(cairo_t* context, const Fixture& fixture) : cr(context), item(fixture), palette(palettes.at(item.palette)) {}

    void draw() {
        const Color matte = item.family == "receipt-roll" ? 0x646d70 : mix(palette.trim, palette.surface, .32);
        rect({0, 0, static_cast<double>(item.width), static_cast<double>(item.height)}, matte);
        const double edge = item.width * .021;
        rect({edge, edge, item.width - 2 * edge, item.height - 2 * edge}, mix(matte, palette.field, .23), 12);
        const double width = 960;
        const double height = width * item.height / item.width;
        const double tilt = item.degrees * std::numbers::pi / 180.;
        const double visibleW = (std::abs(std::cos(tilt)) + std::abs(std::sin(tilt) * item.shear)) * width +
            (std::abs(std::sin(tilt)) + std::abs(std::cos(tilt) * item.shear)) * height;
        const double visibleH = std::abs(std::sin(tilt)) * width + (std::abs(std::cos(tilt)) + std::abs(std::sin(tilt) * item.shear)) * height;
        const double margin = item.legibility == "stress" ? .87 : .90;
        const double scale = std::min(item.width * margin / visibleW, item.height * margin / visibleH);
        cairo_translate(cr, item.width / 2.0, item.height / 2.0);
        cairo_scale(cr, scale, scale);
        cairo_rotate(cr, tilt);
        const cairo_matrix_t skew{1., 0., item.shear, 1., 0., 0.};
        cairo_transform(cr, &skew);
        cairo_translate(cr, -width / 2, -height / 2);
        const Box panel{0, 0, width, height};
        rect({6, 7, width + 2, height + 3}, mix(matte, 0x263036, .53), 11);
        if (item.family == "roadside-tower") tower(panel);
        else if (item.family == "canopy-fascia") fascia(panel);
        else if (item.family == "forecourt-menu") menu(panel);
        else if (item.family == "cash-lane") lane(panel);
        else if (item.family == "window-poster") poster(panel);
        else if (item.family == "pump-displays") pump(panel);
        else if (item.family == "receipt-roll") receipt(panel);
        else if (item.family == "chalk-menu") chalk(panel);
        else if (item.family == "mosaic-wall") mosaic(panel);
        else if (item.family == "roadside-blade") blade(panel);
        else if (item.family == "digital-marquee") marquee(panel);
        else if (item.family == "totem-dual-zone") totem(panel);
        else throw std::runtime_error("unknown layout family");
        if (measured.size() != item.rows.size()) throw std::runtime_error("missing row geometry");
    }

    void metrics(const char* rasterHash, std::uint64_t perceptual, std::uint64_t difference) {
        double minLabel = 1e6;
        double minPrice = 1e6;
        double minContrast = 1e6;
        for (const auto& row : measured) {
            minLabel = std::min(minLabel, row.label.lineHeight);
            minPrice = std::min(minPrice, row.amount.lineHeight);
            minContrast = std::min({minContrast, row.label.ratio, row.amount.ratio});
        }
        std::cout << item.file << '\t' << rasterHash << '\t' << std::fixed << std::setprecision(2)
            << minLabel << '\t' << minPrice << '\t' << hintHeight << '\t' << minContrast << '\t'
            << std::hex << std::setfill('0') << std::setw(16) << perceptual << '\t'
            << std::setw(16) << difference << std::dec << std::setfill(' ');
        for (const auto& row : measured) {
            for (const auto& box : {row.label.pixel, row.amount.pixel}) {
                std::cout << '\t' << static_cast<int>(box.x) << ',' << static_cast<int>(box.y) << ','
                    << static_cast<int>(box.w) << ',' << static_cast<int>(box.h);
            }
        }
        std::cout << '\n';
    }
};

void encode(const std::filesystem::path& output, const Fixture& item, const unsigned char* raw, int stride) {
    const auto close = [](FILE* opened) { std::fclose(opened); };
    std::unique_ptr<FILE, decltype(close)> file(std::fopen(output.c_str(), "wb"), close);
    if (!file) throw std::runtime_error("cannot open output JPEG");
    std::vector<JSAMPLE> rgb(item.width * 3);
    jpeg_compress_struct jpeg{};
    jpeg_error_mgr error{};
    jpeg.err = jpeg_std_error(&error);
    jpeg_create_compress(&jpeg);
    jpeg_stdio_dest(&jpeg, file.get());
    jpeg.image_width = item.width;
    jpeg.image_height = item.height;
    jpeg.input_components = 3;
    jpeg.in_color_space = JCS_RGB;
    jpeg_set_defaults(&jpeg);
    jpeg_set_quality(&jpeg, item.quality, TRUE);
    jpeg.optimize_coding = TRUE;
    jpeg_simple_progression(&jpeg);
    jpeg_start_compress(&jpeg, TRUE);
    while (jpeg.next_scanline < jpeg.image_height) {
        const auto* scanline = reinterpret_cast<const std::uint32_t*>(raw + jpeg.next_scanline * stride);
        for (int i = 0; i < item.width; i++) {
            rgb[3 * i] = static_cast<JSAMPLE>(scanline[i] >> 16);
            rgb[3 * i + 1] = static_cast<JSAMPLE>(scanline[i] >> 8);
            rgb[3 * i + 2] = static_cast<JSAMPLE>(scanline[i]);
        }
        JSAMPROW row = rgb.data();
        jpeg_write_scanlines(&jpeg, &row, 1);
    }
    jpeg_finish_compress(&jpeg);
    jpeg_destroy_compress(&jpeg);
}

struct Fingerprints {
    std::uint64_t perceptual, difference;
};

Fingerprints fingerprints(const std::filesystem::path& image) {
    const auto close = [](FILE* opened) { std::fclose(opened); };
    std::unique_ptr<FILE, decltype(close)> file(std::fopen(image.c_str(), "rb"), close);
    if (!file) throw std::runtime_error("cannot read JPEG for perceptual fingerprinting");
    jpeg_decompress_struct jpeg{};
    jpeg_error_mgr error{};
    jpeg.err = jpeg_std_error(&error);
    jpeg_create_decompress(&jpeg);
    jpeg_stdio_src(&jpeg, file.get());
    jpeg_read_header(&jpeg, TRUE);
    jpeg.out_color_space = JCS_GRAYSCALE;
    jpeg.scale_num = 1;
    jpeg.scale_denom = 4;
    jpeg_start_decompress(&jpeg);
    const int width = static_cast<int>(jpeg.output_width);
    const int height = static_cast<int>(jpeg.output_height);
    std::vector<JSAMPLE> gray(width * height);
    while (jpeg.output_scanline < jpeg.output_height) {
        JSAMPROW row = gray.data() + jpeg.output_scanline * width;
        jpeg_read_scanlines(&jpeg, &row, 1);
    }
    jpeg_finish_decompress(&jpeg);
    jpeg_destroy_decompress(&jpeg);
    const auto average = [&](int x0, int y0, int x1, int y1) {
        double sum = 0;
        for (int y = y0; y < y1; y++) {
            for (int x = x0; x < x1; x++) sum += gray[y * width + x];
        }
        return sum / ((x1 - x0) * (y1 - y0));
    };
    constexpr int size = 32;
    constexpr int low = 8;
    std::array<std::array<double, size>, size> small{};
    for (int y = 0; y < size; y++) {
        for (int x = 0; x < size; x++) {
            small[y][x] = average(x * width / size, y * height / size, (x + 1) * width / size, (y + 1) * height / size);
        }
    }
    static const auto cosine = [] {
        std::array<std::array<double, size>, low> basis{};
        for (int i = 0; i < low; i++) {
            for (int x = 0; x < size; x++) basis[i][x] = std::cos((2 * x + 1) * i * std::numbers::pi / (2 * size));
        }
        return basis;
    }();
    std::array<double, low * low> frequencies{};
    for (int v = 0; v < low; v++) {
        for (int u = 0; u < low; u++) {
            double frequency = 0;
            for (int y = 0; y < size; y++) {
                for (int x = 0; x < size; x++) frequency += small[y][x] * cosine[u][x] * cosine[v][y];
            }
            frequencies[v * low + u] = frequency * (u == 0 ? std::numbers::sqrt2 / 2 : 1) * (v == 0 ? std::numbers::sqrt2 / 2 : 1);
        }
    }
    auto sorted = frequencies;
    std::sort(sorted.begin() + 1, sorted.end());
    const double median = sorted[32];
    std::uint64_t perceptual = 0;
    for (std::size_t i = 1; i < frequencies.size(); i++) {
        if (frequencies[i] > median) perceptual |= 1ULL << i;
    }
    std::uint64_t difference = 0;
    for (int y = 0; y < 8; y++) {
        const auto cell = [&](int x) {
            return average(x * width / 9, y * height / 8, (x + 1) * width / 9, (y + 1) * height / 8);
        };
        for (int x = 0; x < 8; x++) {
            if (cell(x) > cell(x + 1)) difference |= 1ULL << (y * 8 + x);
        }
    }
    return {perceptual, difference};
}

void draw(const std::filesystem::path& output, const Fixture& item) {
    if (item.file.empty() || std::filesystem::path(item.file).filename() != item.file) throw std::runtime_error("unsafe image filename");
    std::unique_ptr<cairo_surface_t, decltype(&cairo_surface_destroy)> surface(cairo_image_surface_create(CAIRO_FORMAT_RGB24, item.width, item.height), cairo_surface_destroy);
    std::unique_ptr<cairo_t, decltype(&cairo_destroy)> context(cairo_create(surface.get()), cairo_destroy);
    Board board(context.get(), item);
    board.draw();
    if (cairo_status(context.get()) != CAIRO_STATUS_SUCCESS) throw std::runtime_error("Cairo render failed");
    cairo_surface_flush(surface.get());
    const auto* bytes = cairo_image_surface_get_data(surface.get());
    const int stride = cairo_image_surface_get_stride(surface.get());
    std::unique_ptr<gchar, decltype(&g_free)> hash(g_compute_checksum_for_data(G_CHECKSUM_SHA256, bytes, stride * item.height), g_free);
    const auto image = output / item.file;
    encode(image, item, bytes, stride);
    const auto [perceptual, difference] = fingerprints(image);
    board.metrics(hash.get(), perceptual, difference);
}
} // namespace

int main(int argc, char** argv) {
    if (argc != 2) return 2;
    for (std::string line; std::getline(std::cin, line);) {
        try {
            draw(argv[1], decode(line));
        } catch (const std::exception& error) {
            std::cerr << line.substr(0, line.find('\t')) << ": " << error.what() << '\n';
            return 1;
        }
    }
}
