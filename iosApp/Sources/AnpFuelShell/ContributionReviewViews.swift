import CoreGraphics
import SwiftUI
import AnpFuelCore

/// Step 3: the prices read in the photo, one row for each fuel, each editable in place. A price read without a name asks
/// for it with one-tap candidates. Blank rows are not sent.
@MainActor
struct ContributionReview: View {
    /// The fuel sheet: for a new row, or for a price without a name.
    private struct FuelChoice: Identifiable {
        let id = UUID()
        let amount: Int64?
    }

    @Environment(\.colorScheme) private var scheme
    @ObservedObject var flow: ContributionFlowModel
    let station: StationRecord
    let openCamera: () -> Void
    let changeStation: () -> Void
    @State private var choice: FuelChoice?
    @State private var added: FuelProduct?
    @State private var isEnlarged = false
    @FocusState private var focused: FuelProduct?

    private var known: [FuelProduct: Int64] {
        var amounts: [FuelProduct: Int64] = [:]
        for product in flow.review.products { amounts[product] = flow.review.amount(product) }
        return amounts
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            ContributionPhotoSummary(
                flow: flow, name: StationText.display(station.name), enlarge: { isEnlarged = true }, openCamera: openCamera
            )
            ContributionReviewNotes(flow: flow)
            if flow.evidence == nil && flow.recoveredDraft == nil && flow.isEditable { conditionPicker }
            prices
            unnamed
            if !flow.review.additional.isEmpty {
                Button { choice = FuelChoice(amount: nil) } label: {
                    IconLabel(title: String(localized: "android.capture_add_fuel"), icon: "add", size: 24)
                }
                .buttonStyle(.abastevoWideText)
                .disabled(!flow.isEditable)
                .accessibilityIdentifier("add-fuel")
            }
            if flow.isEditable {
                Button(String(localized: "android.capture_change_station"), action: changeStation)
                    .buttonStyle(.abastevoWideText)
                    .accessibilityIdentifier("change-station")
            }
        }
        .sheet(item: $choice, onDismiss: { focused = added; added = nil }) { picked in
            FuelSelectionSheet(options: flow.review.additional, amount: picked.amount) { choose($0, for: picked) }
        }
        .fullScreenCover(isPresented: $isEnlarged) {
            if let photo = flow.photo { ContributionPhotoPage(flow: flow, photo: photo) }
        }
        .toolbar {
            ToolbarItemGroup(placement: .keyboard) {
                Spacer()
                Button(String(localized: "capture.keyboard_done")) { focused = nil }
            }
        }
    }

    private func choose(_ product: FuelProduct, for picked: FuelChoice) {
        if let amount = picked.amount { flow.review.name(amount, as: product) } else {
            flow.review.add(product)
            added = product
        }
        choice = nil
    }

    private var conditionPicker: some View {
        CardPicker(String(localized: "capture.condition"), selection: Binding(get: { flow.condition }, set: { flow.choose($0) })) {
            ForEach(PriceConditionKind.allCases) { kind in Text(kind.localizedLabel).tag(kind) }
        }
    }

    @ViewBuilder
    private var prices: some View {
        let rows = flow.review.rows
        if !rows.isEmpty {
            RowsCard {
                ForEach(rows) { product in
                    if product != rows.first { RowDivider() }
                    ContributionPriceRow(
                        product: product,
                        text: Binding(get: { flow.review.text(product) }, set: { flow.review.edit(product, text: $0) }),
                        isMarked: flow.review.marked.contains(product), others: flow.review.additional, focus: $focused,
                        remove: {
                            focused = nil
                            flow.review.remove(product)
                        },
                        reassign: { flow.review.reassign(product, to: $0) }
                    )
                }
            }
            .disabled(!flow.isEditable)
        }
    }

    @ViewBuilder
    private var unnamed: some View {
        let options = flow.review.additional
        ForEach(flow.review.unnamed, id: \.self) { amount in
            let suggestions = ContributionPrices.likelyFuels(amountMilli: amount, known: known, options: options)
            ContributionUnnamedPrice(
                amount: amount, suggestions: suggestions, hasMore: options.count > suggestions.count,
                pick: { flow.review.name(amount, as: $0) },
                other: { choice = FuelChoice(amount: amount) },
                ignore: { flow.review.ignoreUnnamed(amount) }
            )
            .disabled(!flow.isEditable)
        }
    }
}

// MARK: - Photo

/// The board photo in small, whose prices these are and the two things to do with the photo.
@MainActor
private struct ContributionPhotoSummary: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.scenePhase) private var phase
    @ObservedObject var flow: ContributionFlowModel
    let name: String
    let enlarge: () -> Void
    let openCamera: () -> Void

    private var status: String? {
        if flow.isReading { return String(localized: "android.capture_recognizing") }
        let count = flow.review.filled + flow.review.unnamed.count
        guard flow.photo != nil, count > 0 else { return nil }
        return String(localized: "android.capture_prices_in_photo", defaultValue: "\(count) prices in the photo")
    }

    var body: some View {
        RowsCard {
            HStack(spacing: 12) {
                thumbnail
                VStack(alignment: .leading, spacing: 2) {
                    Text(name).font(.titleMediumBold).foregroundStyle(AbastevoTheme.primary(scheme))
                    if let status {
                        Text(status).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
                    }
                    actions.padding(.top, 4)
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .padding(12)
            if flow.isReading { ProgressView().padding(.bottom, 12) }
        }
    }

    private var actions: some View {
        FlowRow(spacing: 8, lineSpacing: 8) {
            if flow.photo != nil {
                Button(String(localized: "android.capture_enlarge"), action: enlarge)
                Button(String(localized: "android.capture_new_photo"), action: openCamera).disabled(!flow.isEditable)
            } else {
                Button(String(localized: "android.capture_take_photo"), action: openCamera).disabled(!flow.isEditable)
            }
        }
        .buttonStyle(.abastevoText)
    }

    @ViewBuilder
    private var thumbnail: some View {
        let shape = RoundedRectangle(cornerRadius: 8, style: .continuous)
        if let photo = flow.photo, phase == .active {
            Button(action: enlarge) {
                #if canImport(Vision) && canImport(ImageIO)
                Image(decorative: BoardVision.thumbnail(photo, board: flow.board), scale: 1)
                    .resizable()
                    .scaledToFill()
                    .frame(width: 84, height: 84)
                    .clipShape(shape)
                    .contentShape(shape)
                #endif
            }
            .buttonStyle(.plain)
            // The labelled button beside it does the same for a screen reader.
            .accessibilityHidden(true)
        } else {
            AbIcon("photo_camera", size: 28)
                .foregroundStyle(AbastevoTheme.muted(scheme))
                .frame(width: 84, height: 84)
                .overlay { shape.strokeBorder(AbastevoTheme.divider(scheme)) }
        }
    }
}

/// What the reading could not do, and which photo is never sent.
@MainActor
private struct ContributionReviewNotes: View {
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var flow: ContributionFlowModel

    var body: some View {
        if flow.recoveredDraft != nil { note(String(localized: "capture.recover_body")) }
        if flow.evidenceExpired {
            warning(String(localized: "community.photo.grantInvalid"))
        } else if flow.photo != nil && flow.evidence == nil && flow.submitted.isEmpty {
            note(String(localized: "capture.local_photo"))
        } else if flow.isManual {
            note(String(localized: "capture.no_upload"))
        }
        if flow.readingFailed { warning(String(localized: "android.capture_recognition_unavailable")) }
        if flow.review.conditional { warning(String(localized: "android.capture_conditional_warning")) }
        if CommunityWire.conditionWire(flow.condition) == nil { warning(String(localized: "community.price.pixUnavailable")) }
        if flow.photo != nil, flow.review.products.isEmpty, flow.review.unnamed.isEmpty, !flow.isReading, !flow.readingFailed {
            Text(String(localized: "android.capture_no_recognition")).font(.bodyMedium).foregroundStyle(AbastevoTheme.primary(scheme))
        }
    }

    private func note(_ text: String) -> some View {
        Text(text).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
    }

    private func warning(_ text: String) -> some View {
        Text(text).font(.bodyMedium).foregroundStyle(AbastevoTheme.error(scheme))
    }
}

// MARK: - Rows

/// Prices are in reais in every language.
enum ReaisField {
    static let sign = "R$"
    static let empty = "0,00"
}

/// One fuel and its price. A tap anywhere edits the price; the pencil turns into a remove button meanwhile.
private struct ContributionPriceRow: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.isEnabled) private var isEnabled
    let product: FuelProduct
    @Binding var text: String
    let isMarked: Bool
    let others: [FuelProduct]
    let focus: FocusState<FuelProduct?>.Binding
    let remove: () -> Void
    let reassign: (FuelProduct) -> Void

    private var isFocused: Bool { focus.wrappedValue == product }
    private var ink: Color { isMarked ? AbastevoTheme.error(scheme) : AbastevoTheme.primary(scheme) }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 12) {
                FuelIcon(product, size: 36)
                VStack(alignment: .leading, spacing: 0) {
                    Text(product.localizedName).font(.titleSmallBold).foregroundStyle(AbastevoTheme.primary(scheme))
                    Text(product.contributionUnit).font(.bodyMedium).foregroundStyle(AbastevoTheme.muted(scheme))
                    if typeSize.isContributionStacked { price }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                HStack(spacing: 0) {
                    if !typeSize.isContributionStacked { price }
                    trailing
                }
            }
            .padding(.leading, 12)
            .padding(.trailing, 4)
            .padding(.vertical, 6)
            .frame(minHeight: 60)
            .contentShape(Rectangle())
            .onTapGesture { if isEnabled { focus.wrappedValue = product } }
            if isFocused { Rectangle().fill(AbastevoTheme.primary(scheme)).frame(height: 2) }
            if isMarked {
                Text(String(localized: "android.capture_fuel_invalid"))
                    .font(.bodySmall)
                    .foregroundStyle(AbastevoTheme.error(scheme))
                    .padding(EdgeInsets(top: 0, leading: 60, bottom: 10, trailing: 12))
            }
        }
        .contextMenu {
            if isEnabled {
                ForEach(others) { other in Button(other.localizedName) { reassign(other) } }
            }
        }
    }

    private var price: some View {
        HStack(spacing: 4) {
            Text(ReaisField.sign).font(.labelLarge).foregroundStyle(ink).accessibilityHidden(true)
            // As wide as the digits, so the fuel name keeps the rest of the row.
            Text(text.isEmpty ? ReaisField.empty : text)
                .font(.display(24, .bold))
                .lineLimit(1)
                .padding(.trailing, 3)
                .opacity(0)
                .accessibilityHidden(true)
                .overlay { field }
        }
    }

    private var field: some View {
        TextField(
            product.localizedName, text: $text,
            prompt: Text(ReaisField.empty).foregroundStyle(AbastevoTheme.muted(scheme).opacity(0.6))
        )
        .textFieldStyle(.plain)
        .font(.display(24, .bold))
        .foregroundStyle(ink)
        .tint(AbastevoTheme.primary(scheme))
        #if os(iOS)
        .keyboardType(.decimalPad)
        #endif
        .focused(focus, equals: product)
        .accessibilityLabel(product.localizedName + ", " + product.contributionUnit)
        .accessibilityIdentifier("price-" + product.rawValue)
        .accessibilityAction(named: Text(String(localized: "android.capture_remove_fuel"))) { if isEnabled { remove() } }
    }

    @ViewBuilder
    private var trailing: some View {
        if isFocused && isEnabled {
            Button(action: remove) {
                AbIcon("close").foregroundStyle(AbastevoTheme.primary(scheme)).frame(width: 48, height: 48).contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(String(localized: "android.capture_remove_fuel") + " · " + product.localizedName)
        } else {
            AbIcon("edit", size: 20).foregroundStyle(AbastevoTheme.muted(scheme)).frame(width: 48, height: 48)
        }
    }
}

/// A price the photo gave without a fuel: the likely names are one tap away.
private struct ContributionUnnamedPrice: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.dynamicTypeSize) private var typeSize
    let amount: Int64
    let suggestions: [FuelProduct]
    let hasMore: Bool
    let pick: (FuelProduct) -> Void
    let other: () -> Void
    let ignore: () -> Void

    private var shown: String { CapturePriceReview.typed(amount) }

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(spacing: 8) {
                VStack(alignment: .leading, spacing: 0) {
                    Text(String(localized: "android.capture_which_fuel"))
                        .font(.titleSmallBold)
                        .accessibilityAddTraits(.isHeader)
                    if typeSize.isContributionStacked { ContributionAmount(text: shown) }
                    Text(String(localized: "android.capture_missing_name"))
                        .font(.bodyMedium)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                if !typeSize.isContributionStacked { ContributionAmount(text: shown) }
                Button(action: ignore) {
                    AbIcon("close", size: 20)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                        .frame(width: 48, height: 48)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel(String(format: String(localized: "android.capture_ignore_price"), ReaisField.sign + " " + shown))
            }
            FlowRow(spacing: 8, lineSpacing: 8) {
                ForEach(suggestions) { fuel in
                    suggestion(fuel.localizedName) { pick(fuel) }.accessibilityIdentifier("suggest-" + fuel.rawValue)
                }
                if hasMore {
                    suggestion(String(localized: "android.capture_other_fuel"), action: other)
                        .accessibilityIdentifier("suggest-other")
                }
            }
            .padding(.trailing, 12)
        }
        .foregroundStyle(AbastevoTheme.primary(scheme))
        .padding(EdgeInsets(top: 8, leading: 16, bottom: 12, trailing: 4))
        .background(AbastevoTheme.cardBackground(scheme), in: RoundedRectangle(cornerRadius: 16, style: .continuous))
        .overlay { RoundedRectangle(cornerRadius: 16, style: .continuous).strokeBorder(AbastevoTheme.primary(scheme), lineWidth: 2) }
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("unnamed-price")
    }

    /// Android's outlined button with round ends.
    private func suggestion(_ title: String, action: @escaping () -> Void) -> some View {
        Button(title, action: action)
            .buttonStyle(ContributionSuggestionStyle())
    }
}

private struct ContributionSuggestionStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View { Label(configuration: configuration) }

    private struct Label: View {
        @Environment(\.colorScheme) private var scheme
        @Environment(\.isEnabled) private var isEnabled
        let configuration: ButtonStyleConfiguration

        var body: some View {
            configuration.label
                .font(.labelLarge)
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .padding(.horizontal, 12)
                .frame(minHeight: 48)
                .overlay { Capsule().strokeBorder(AbastevoTheme.primary(scheme), lineWidth: 1.5) }
                .opacity(configuration.isPressed ? 0.7 : (isEnabled ? 1 : 0.45))
                .contentShape(Capsule())
        }
    }
}

private struct ContributionAmount: View {
    let text: String

    var body: some View {
        (Text(ReaisField.sign + " ").font(.labelLarge) + Text(verbatim: text).font(.display(24, .bold)))
            .fixedSize()
    }
}

// MARK: - Send

/// Fixed below the list: what still blocks or follows the sending, right above the button.
@MainActor
struct ContributionSubmitBar: View {
    @Environment(\.colorScheme) private var scheme
    /// Its account state also decides whether the prices can be sent.
    @ObservedObject var viewModel: AppStateViewModel
    @ObservedObject var flow: ContributionFlowModel

    private var title: String {
        let count = flow.review.filled
        return count == 1 ? String(localized: "android.capture_single_price")
            : String(format: String(localized: "android.capture_send_prices"), count)
    }

    var body: some View {
        VStack(spacing: 0) {
            RowDivider()
            VStack(alignment: .leading, spacing: 8) {
                if let problem = flow.problem {
                    Text(problem).font(.bodyMedium).foregroundStyle(AbastevoTheme.error(scheme))
                }
                if !flow.review.unnamed.isEmpty && flow.isEditable {
                    let count = flow.review.unnamed.count
                    Text(String(localized: "android.capture_unnamed_left", defaultValue: "\(count) prices without a name will not be sent."))
                        .font(.bodySmall)
                        .foregroundStyle(AbastevoTheme.muted(scheme))
                }
                if flow.needsConfirmation { confirmation }
                Button { flow.send() } label: { CoinsBusyLabel(title: title, isBusy: flow.celebration.isWaiting).frame(minHeight: 36) }
                    .buttonStyle(.abastevoWideFilled)
                    .disabled(!flow.canSend)
                    .accessibilityIdentifier("send-prices")
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 12)
        }
        .background(AbastevoTheme.screenBackground(scheme))
    }

    private var confirmation: some View {
        Button { flow.review.confirmOrdinary(!flow.review.ordinaryConfirmed) } label: {
            HStack(spacing: 12) {
                AbIcon(flow.review.ordinaryConfirmed ? "check_box" : "check_box_outline_blank")
                Text(String(localized: "android.capture_default_confirmation"))
                    .font(.bodyMedium)
                    .multilineTextAlignment(.leading)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .foregroundStyle(AbastevoTheme.primary(scheme))
            .frame(minHeight: 48)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .disabled(!flow.isEditable)
        .accessibilityAddTraits(flow.review.ordinaryConfirmed ? .isSelected : [])
    }
}

// MARK: - Fuel sheet

struct FuelSelectionSheet: View {
    @Environment(\.colorScheme) private var scheme
    let options: [FuelProduct]
    let amount: Int64?
    let pick: (FuelProduct) -> Void

    var body: some View {
        ContributionSheet(title: String(localized: "android.capture_choose_fuel")) {
            if let amount {
                Text(ReaisField.sign + " " + CapturePriceReview.typed(amount))
                    .font(.display(28, .bold))
                    .foregroundStyle(AbastevoTheme.primary(scheme))
            }
            VStack(spacing: 0) {
                ForEach(options) { fuel in
                    Button { pick(fuel) } label: { row(fuel) }
                        .buttonStyle(.plain)
                        .accessibilityIdentifier("choose-" + fuel.rawValue)
                }
            }
        }
    }

    private func row(_ fuel: FuelProduct) -> some View {
        HStack(spacing: 12) {
            FuelIcon(fuel, size: 32)
            Text(fuel.localizedName)
                .font(.titleMedium)
                .foregroundStyle(AbastevoTheme.primary(scheme))
                .frame(maxWidth: .infinity, alignment: .leading)
            AbIcon("chevron_right").foregroundStyle(AbastevoTheme.muted(scheme))
        }
        .padding(.vertical, 14)
        .contentShape(Rectangle())
    }
}

// MARK: - Large photo

/// The photo at full size: zoom, crop to the frame or read the original again.
@MainActor
private struct ContributionPhotoPage: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.colorScheme) private var scheme
    @ObservedObject var flow: ContributionFlowModel
    let photo: CGImage

    /// The title, the buttons and the spaces around them.
    private static let controls: CGFloat = 300

    var body: some View {
        GeometryReader { space in
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    ContributionSheetHeader(title: String(localized: "android.capture_photo_content")) { dismiss() }
                    BoardCropPhoto(
                        photo: photo, board: flow.board, isEnabled: flow.isEditable,
                        height: max(240, min(space.size.height - Self.controls, photoHeight(in: space.size)))
                    ) { cut in
                        dismiss()
                        #if canImport(Vision) && canImport(ImageIO)
                        flow.read(cut: cut)
                        #endif
                    }
                    Button {
                        dismiss()
                        #if canImport(Vision) && canImport(ImageIO)
                        flow.readAgain()
                        #endif
                    } label: {
                        Text(String(localized: "android.capture_read_again")).multilineTextAlignment(.center)
                    }
                    .buttonStyle(.abastevoWideOutlined)
                    .disabled(!flow.isEditable)
                    hints
                    Button(String(localized: "android.vehicle_remove_photo"), role: .destructive) {
                        dismiss()
                        flow.removePhoto()
                    }
                    .buttonStyle(.abastevoWideText)
                    .disabled(!flow.isEditable)
                }
                .padding(16)
            }
            .scrollBounceBehavior(.basedOnSize)
        }
        .background(AbastevoTheme.screenBackground(scheme).ignoresSafeArea())
        // The status bar is always light, so it needs the black strip of the page bars.
        .safeAreaInset(edge: .top, spacing: 0) {
            Color.black.frame(height: 1).background(Color.black.ignoresSafeArea(edges: .top))
        }
        .privacySensitive()
        .abastevoDefaults()
        .accessibilityIdentifier("enlarged-photo")
    }

    private func photoHeight(in space: CGSize) -> CGFloat {
        let isUpright = photo.height >= photo.width && space.height >= space.width
        let ratio: CGFloat = isUpright ? 0.75 : 4.0 / 3.0
        return (space.width - 32) / ratio
    }

    @ViewBuilder
    private var hints: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(flow.board != nil ? String(localized: "android.capture_board_found") : String(localized: "android.capture_review_hint"))
                .font(.bodyMedium)
            if flow.evidence != nil { Text(String(localized: "capture.crop_note")).font(.bodySmall) }
        }
        .foregroundStyle(AbastevoTheme.muted(scheme))
    }
}

/// A fixed crop frame over a photo that zooms from 1 to 5 times and moves under it. A double tap shows it whole again.
@MainActor
private struct BoardCropPhoto: View {
    @Environment(\.colorScheme) private var scheme
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.scenePhase) private var phase
    let photo: CGImage
    let board: LiveBoardZoom.Board?
    let isEnabled: Bool
    let height: CGFloat
    let crop: (CGImage) -> Void
    private static let share = CGFloat(BoardPhotoViewport.cropShare)
    @State private var port = BoardPhotoViewport()
    @State private var zoomStart: Double?
    @State private var dragStart: BoardPhotoViewport?
    @State private var area = CGSize.zero

    var body: some View {
        VStack(spacing: 12) {
            viewport
            Button(String(localized: "android.capture_crop"), action: cut)
                .buttonStyle(.abastevoWideOutlined)
                .disabled(!isEnabled || area == .zero)
        }
    }

    private var viewport: some View {
        ZStack {
            Color.black.opacity(0.08)
            Image(photo, scale: 1, label: Text(String(localized: "android.capture_photo_content")))
                .resizable()
                .scaledToFit()
                .scaleEffect(CGFloat(port.scale))
                .offset(x: CGFloat(port.x), y: CGFloat(port.y))
                .opacity(phase == .active ? 1 : 0)
            RoundedRectangle(cornerRadius: 8, style: .continuous)
                .strokeBorder(AbastevoTheme.primary(scheme), lineWidth: 2)
                .frame(width: area.width * Self.share, height: area.height * Self.share)
                .allowsHitTesting(false)
        }
        .frame(maxWidth: .infinity)
        .frame(height: height)
        .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
        .contentShape(Rectangle())
        .background {
            GeometryReader { space in
                Color.clear
                    .onAppear { open(space.size) }
                    .onChange(of: space.size) { _, size in open(size) }
            }
        }
        .onTapGesture(count: 2) { glide(to: BoardPhotoViewport()) }
        .gesture(zoom.simultaneously(with: drag))
        .accessibilityZoomAction { action in
            var next = port
            next.scale *= action.direction == .zoomIn ? 1.25 : 0.8
            port = limited(next)
        }
    }

    private var zoom: some Gesture {
        MagnifyGesture()
            .onChanged { value in
                let from = zoomStart ?? port.scale
                zoomStart = from
                var next = port
                next.scale = from * Double(value.magnification)
                port = limited(next)
            }
            .onEnded { _ in zoomStart = nil }
    }

    private var drag: some Gesture {
        DragGesture(minimumDistance: 4)
            .onChanged { value in
                let from = dragStart ?? port
                dragStart = from
                var next = port
                next.x = from.x + Double(value.translation.width)
                next.y = from.y + Double(value.translation.height)
                port = limited(next)
            }
            .onEnded { _ in dragStart = nil }
    }

    private func limited(_ next: BoardPhotoViewport) -> BoardPhotoViewport {
        next.limited(width: Double(area.width), height: Double(area.height))
    }

    private func glide(to next: BoardPhotoViewport) {
        withAnimation(reduceMotion ? nil : .easeInOut(duration: 0.45)) { port = next }
    }

    /// Glides to the board that the reading found.
    private func open(_ size: CGSize) {
        guard size.width > 0, size.height > 0, size != area else { return }
        area = size
        guard let board, let framed = BoardPhotoViewport.framing(
            board, imageWidth: photo.width, imageHeight: photo.height, width: Double(size.width), height: Double(size.height)
        ) else {
            port = BoardPhotoViewport()
            return
        }
        glide(to: framed)
    }

    private func cut() {
        guard let frame = port.crop(
            imageWidth: photo.width, imageHeight: photo.height, width: Double(area.width), height: Double(area.height)
        ), let image = photo.cropping(to: CGRect(x: frame.left, y: frame.top, width: frame.width, height: frame.height)) else { return }
        crop(image)
    }
}

extension FuelProduct {
    /// The unit under the fuel name of a price under review.
    var contributionUnit: String {
        switch self {
        case .cng: return String(localized: "android.capture_unit_cubic")
        case .lpgP13: return String(localized: "android.capture_unit_cylinder")
        default: return String(localized: "android.capture_unit_liter")
        }
    }
}
