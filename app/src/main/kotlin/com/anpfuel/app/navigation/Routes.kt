package com.anpfuel.app.navigation

import com.anpfuel.domain.valueobject.FuelProduct

object Routes {
    const val ONBOARDING = "onboarding"
    const val AUTH = "auth"
    const val ACCOUNT = "account"

    /** Account > Blocked users (BUC-SAFE-04); carries no account or block identifier. */
    const val BLOCKED_USERS = "account/blocked-users"
    const val ENTERPRISE_INVITATION = "enterprise/invitation"
    const val ENTERPRISE_CONTEXT = "enterprise/context"
    const val ENTERPRISE_REAUTH = "enterprise/reauth"
    const val PREMIUM = "premium"
    const val PREMIUM_MANAGEMENT = "premium-management"
    const val LEDGER_SYNC = "ledger-sync"
    const val HOME = "home"
    const val EXPLORE = "home"
    const val COMMUNITY = "community"
    const val MAP = "map"
    const val MAP_CITY = "map/city"
    const val MAP_SAVED = "map/saved"
    const val MAP_PLAN = "map/plan/{tripId}"
    fun mapPlan(tripId: String): String {
        require(java.util.UUID.fromString(tripId).toString() == tripId)
        return "map/plan/$tripId"
    }

    /** Stations that need a price, on the map; the optional station starts selected. */
    const val MISSIONS_MAP = "map/missions?stationId={stationId}"
    fun missionsMap(stationId: String? = null): String = "map/missions" + stationId?.let { "?stationId=$it" }.orEmpty()

    const val COINS_WALLET = "coins/wallet"
    const val COINS_JOIN = "coins/join"
    const val PROFILE = "profile"
    const val CONTRIBUTORS = "contributors"
    const val CONTRIBUTOR_CLAIM = "contributor-claim"
    const val CONTRIBUTOR_PROFILE = "contributor-profile"
    const val DRIVER_HUB = "driver-hub"
    const val GAMES = "games"
    const val LOCATION = "location"
    const val HISTORY = "history"
    const val STATIONS = "stations"
    const val STATIONS_WITH_FUEL = "stations/{fuelProduct}"
    const val SETTINGS = "settings"
    const val NOTIFICATIONS = "notifications"
    const val HELP = "help"
    const val HELPDESK = "helpdesk"
    const val HELPDESK_NEW = "helpdesk/new"
    const val HELPDESK_REPORT_ARG = "reportId"
    const val HELPDESK_REPORT = "helpdesk/report/{reportId}"

    /** Route for a server-supplied report id, or null when it is malformed. */
    fun helpdeskReportOrNull(reportId: String): String? = canonicalForumId(reportId)?.let { "helpdesk/report/$it" }
    const val PRIVACY = "privacy"
    const val VEHICLES = "vehicles"
    const val VEHICLE_ENTRIES = "vehicle-entries/{vehicleId}"
    const val VEHICLE_ENTRIES_ACTION = "vehicle-entries/{vehicleId}?action={action}&centavos={centavos}"

    fun vehicleEntries(vehicleId: String): String {
        require(java.util.UUID.fromString(vehicleId).toString() == vehicleId)
        return "vehicle-entries/$vehicleId"
    }

    const val DRIVER_WORK = "driver-work/{vehicleId}"

    fun driverWork(vehicleId: String): String {
        require(java.util.UUID.fromString(vehicleId).toString() == vehicleId)
        return "driver-work/$vehicleId"
    }

    fun vehicleEntriesAction(vehicleId: String, action: String): String {
        require(java.util.UUID.fromString(vehicleId).toString() == vehicleId)
        require(action == "refuel" || action == "charge")
        return "vehicle-entries/$vehicleId?action=$action"
    }

    /** Opens the expense form with a toll amount; the person still saves it. */
    fun vehicleTollExpense(vehicleId: String, centavos: Long): String {
        require(java.util.UUID.fromString(vehicleId).toString() == vehicleId)
        require(centavos in 1..MAX_TOLL_EXPENSE_CENTAVOS)
        return "vehicle-entries/$vehicleId?action=toll&centavos=$centavos"
    }

    /** The prefilled amount of a route, or null when it is missing or out of range. */
    fun tollExpenseCentavos(action: String, centavos: String): Long? =
        centavos.toLongOrNull()?.takeIf { action == "toll" && it in 1..MAX_TOLL_EXPENSE_CENTAVOS }

    private const val MAX_TOLL_EXPENSE_CENTAVOS = 10_000_000L

    /** Carries only where the plan comes from; the route itself stays in memory. */
    const val TRIP_CALCULATOR = "trip-calculator?fromRoute={fromRoute}"
    fun tripCalculator(fromRoute: Boolean): String = "trip-calculator?fromRoute=$fromRoute"

    const val CHARGING_EXPLORE = "charging-explore/{vehicleId}"
    const val CHARGING_COMMUNITY = "charging-community/{placeId}"

    fun chargingCommunity(placeId: String): String {
        require(java.util.UUID.fromString(placeId).toString() == placeId)
        return "charging-community/$placeId"
    }

    fun chargingExplore(vehicleId: String): String {
        require(java.util.UUID.fromString(vehicleId).toString() == vehicleId)
        return "charging-explore/$vehicleId"
    }

    const val MASTER_EXPLORE = "master-explore"

    const val MONTHLY_INDICATORS = "monthly-indicators/{vehicleId}"

    fun monthlyIndicators(vehicleId: String): String {
        require(java.util.UUID.fromString(vehicleId).toString() == vehicleId)
        return "monthly-indicators/$vehicleId"
    }
    const val WEEK_PICKER = "week_picker"
    const val CAPTURE = "capture"
    const val CONTRIBUTIONS = "contributions"
    const val CAPTURE_WITH_TARGET = "capture?stationId={stationId}&fuel={fuel}"
    const val STATION_CLAIM = "station-claim/{stationId}"
    const val STATION_MANAGEMENT = "station-management/{stationId}"
    fun stationClaim(stationId: String): String = "station-claim/$stationId"
    fun stationManagement(stationId: String): String = "station-management/$stationId"

    const val STATION_PAGE = "station/{stationKey}?fuelProduct={fuelProduct}"
    fun stationPage(stationKey: String, fuel: FuelProduct): String {
        require(com.anpfuel.domain.discovery.StationPageIdentity.parse(stationKey) != null) { "invalid station identity" }
        return "station/$stationKey?fuelProduct=${fuel.name}"
    }

    const val MAP_STATION_PAGE = "map/station/{stationKey}?fuelProduct={fuelProduct}"
    fun mapStationPage(stationKey: String, fuel: FuelProduct): String {
        require(com.anpfuel.domain.discovery.StationPageIdentity.parse(stationKey) != null) { "invalid station identity" }
        return "map/station/$stationKey?fuelProduct=${fuel.name}"
    }

    const val MAP_CHARGING_COMMUNITY = "map/charging/{placeId}"
    fun mapChargingCommunity(placeId: String): String {
        require(java.util.UUID.fromString(placeId).toString() == placeId) { "invalid charging place identity" }
        return "map/charging/$placeId"
    }

    const val STATION_PROFILE = "station-profile/{stationId}"

    const val STATION_QUALITY = "station-quality/{stationId}?fuelProduct={fuelProduct}"
    fun stationQuality(stationId:String,fuel:FuelProduct):String {
        require(java.util.UUID.fromString(stationId).toString()==stationId)
        return "station-quality/$stationId?fuelProduct=${fuel.name}"
    }

    const val QUALITY_REPORTS="quality-reports/{stationId}?fuelProduct={fuelProduct}&revisionId={revisionId}&sampleRef={sampleRef}"
    fun qualityReportHistory():String="quality-reports/own?fuelProduct=GASOLINE_REGULAR&revisionId=&sampleRef="
    fun qualityReports(stationId:String,fuel:FuelProduct,revisionId:String?=null,sampleRef:String?=null):String {
        require(com.anpfuel.domain.quality.qualityReportId(stationId))
        require((revisionId==null)==(sampleRef==null))
        require(revisionId==null || com.anpfuel.domain.quality.qualityReportId(revisionId))
        val sample=sampleRef?.let {java.net.URLEncoder.encode(it,"UTF-8").replace("+","%20")}.orEmpty()
        return "quality-reports/$stationId?fuelProduct=${fuel.name}&revisionId=${revisionId.orEmpty()}&sampleRef=$sample"
    }

    fun stationProfile(stationId: String): String = "station-profile/$stationId"

    const val SUGGEST = "suggest"
    const val SUGGEST_CHARGING = "suggest/charging"

    const val OCCURRENCE_EXPLORER = "occurrence-explorer"
    const val OCCURRENCE_DETAIL = "occurrence-detail/{recordId}"
    fun occurrenceDetail(recordId: String): String {
        require(java.util.UUID.fromString(recordId).toString() == recordId)
        return "occurrence-detail/$recordId"
    }

    fun stations(fuelProduct: FuelProduct): String = "stations/${fuelProduct.name}"

    /** Contextual capture for one canonical station + wire fuel (P37-T01). */
    fun capture(stationId: String, fuelProductWire: String): String =
        "capture?stationId=$stationId&fuel=$fuelProductWire"

    /** Capture for a station that needs any price; the driver confirms the fuels of the board. */
    fun capture(stationId: String): String = "capture?stationId=$stationId"

    const val FORUM_FEED = "forum/feed"
    const val FORUM_POST = "forum/posts/{postId}"
    fun forumPost(postId: String): String {
        val id = requireNotNull(canonicalForumId(postId)) { "invalid post id" }
        return "forum/posts/$id"
    }

    /** Route for a server-supplied post id, or null when it is malformed. */
    fun forumPostOrNull(postId: String): String? = canonicalForumId(postId)?.let { "forum/posts/$it" }

    const val FORUM_NEW_TOPIC = "forum/topics/new"
    const val FORUM_EDIT_TOPIC = "forum/topics/{topicId}/edit"
    fun forumEditTopic(topicId: String): String {
        val id = requireNotNull(canonicalForumId(topicId)) { "invalid topic id" }
        return "forum/topics/$id/edit"
    }

    /** Route for a server-supplied topic id, or null when it is malformed. */
    fun forumEditTopicOrNull(topicId: String): String? = canonicalForumId(topicId)?.let { "forum/topics/$it/edit" }

    private val FORUM_ID = Regex("^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$")

    // UUIDs compare case-insensitively; routes always carry the lowercase form.
    private fun canonicalForumId(raw: String): String? = raw.trim().takeIf(FORUM_ID::matches)?.lowercase()
}
