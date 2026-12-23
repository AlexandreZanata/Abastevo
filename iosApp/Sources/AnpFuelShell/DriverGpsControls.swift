import AnpFuelCore
import SwiftUI

struct DriverGpsControls: View {
    @ObservedObject var viewModel: AppStateViewModel
    let shiftId: String
    let isShiftRunning: Bool

    var body: some View {
        let gps = viewModel.driverGPS
        let isRecording = gps.isRunning && gps.shiftId == shiftId
        WorkHeading(text: String(localized: "driver.work.gps"))
        Text(String(localized: "driver.work.gps_hint")).font(.bodyMedium)
        if gps.shiftId == shiftId {
            status(gps.phase)
        }
        Button(String(localized: "driver.gps_start")) { viewModel.startDriverGps(shiftId: shiftId) }
            .buttonStyle(.abastevoWideOutlined)
            .disabled(!isShiftRunning || isRecording || !viewModel.isDriverGpsAvailable(shiftId: shiftId))
        Button(String(localized: "driver.gps_stop")) { gps.stop() }
            .buttonStyle(.abastevoWideOutlined)
            .disabled(!isRecording)
    }

    @ViewBuilder
    private func status(_ phase: DriverGpsCoordinator.Phase) -> some View {
        switch phase {
        case .idle:
            EmptyView()
        case .requestingPermission:
            Text(String(localized: "driver.gps_waiting_permission"))
        case .recording(let metres, let weakSignal):
            Text(String(localized: "driver.gps_recording"))
                .font(.titleSmall)
            if let metres {
                let distance = LedgerFormat.kilometres(metres)
                Text(String(localized: "driver.gps_distance_value", defaultValue: "GPS estimate · \(distance)"))
            }
            if weakSignal {
                Text(String(localized: "driver.gps_weak_signal"))
                    .font(.bodySmall)
                    .foregroundStyle(.secondary)
            }
        case .interrupted:
            Text(String(localized: "driver.gps_interrupted"))
        case .stopped(let metres, let incomplete):
            if let metres {
                Text(DriverGpsEstimateText.label(metres: metres, incomplete: incomplete))
                if incomplete {
                    Text(String(localized: "driver.gps_incomplete"))
                        .font(.bodySmall)
                        .foregroundStyle(.secondary)
                }
            } else {
                Text(String(localized: "driver.gps_distance_required"))
            }
        case .permissionDenied:
            Text(String(localized: "driver.gps_permission_denied"))
        case .unavailable:
            Text(String(localized: "driver.gps_unavailable"))
        case .storageUnavailable:
            Text(String(localized: "driver.gps_storage_unavailable"))
        }
    }
}

/// One label for a shift's GPS estimate, live or finished. An incomplete estimate says so.
enum DriverGpsEstimateText {
    static func label(metres: Int64, incomplete: Bool) -> String {
        let distance = LedgerFormat.kilometres(metres)
        if incomplete {
            return String(localized: "driver.gps_distance_incomplete_value", defaultValue: "GPS estimate (incomplete) · \(distance)")
        }
        return String(localized: "driver.gps_distance_value", defaultValue: "GPS estimate · \(distance)")
    }
}
