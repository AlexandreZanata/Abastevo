#!/usr/bin/env python3
"""Trace Android screens to Swift entry points, related XCTest results and manual acceptance.

The output is a Markdown review aid. A related test result never certifies a whole screen.
Use an immutable revision in both the checkout and the Xcode job.
"""

import argparse
import re
import subprocess
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
IOS = ROOT / "iosApp"
SHELL = IOS / "Sources/AnpFuelShell"
TESTS = IOS / "Tests/AnpFuelCoreTests"
ANDROID = ROOT / "app/src/main/kotlin"

# Screen stem, Swift UI sources, related suites, acceptance case.
FLOWS = """
Account|AccountPageViews AccountAccessViews AccountExportViews|AccountAccess AccountDataExport|Reautenticar, trocar e-mail, exportar e apagar a conta
Auth|AccountAccessViews ProfileTabViews|PortableAuthFlow AccountAccess|Apple, Google, chave, vínculo, cancelamento e recuperação
BlockedUsers|CommunitySafetyViews|CommunitySafetyClient|Bloquear e desbloquear entre sessões
Capture|ContributionFlowModel ContributionFlowViews ContributionStationPickerViews ContributionCameraViews BoardCameraSession BoardVision ContributionReviewViews ReceiptCameraView|ContributionFlow FuelBoardOcr PortableOcrAndFraming PortablePhotoFlow|Câmera real, recusa, OCR, sanitização e falha de envio
ChargingCommunity|ChargingCommunityViews|ChargingReports|Relato, correção, recusa e reenvio sem duplicação
ChargingExplore|EvCatalogViews|EvCatalog EvTripPlanning|Filtros, conectores, alcance, rota e dados ausentes
ChecklistRun|EnterpriseChecklistsView EnterpriseReturnChecklistView|EnterpriseReturnChecklist|Saída, retorno e foto obrigatória com recibo
Claim|ProjectContributorViews|CommunitySafetyClient|Validar a titularidade de um perfil de colaborador
Community|CommunityFeedViews CommunityDriverViews CommunityPriceActionsRow|CommunityFeedRules CommunityPriceActions CommunityDriver DriverRankingActions ObservationActions|Ranking, voto repetido, publicação própria e denúncia
CoinsJoin|CoinsJoinView|CoinsModels CoinsAccount|Conta, permissão de localização, participação e recusa
CoinsWallet|CoinsWalletScreen CoinsStyle CoinsText|CoinsModels CoinsAccount CoinsRules CoinsClient|Saldo, troca confirmada, limites, extrato, saída e programa pausado
CompanyNotice|EnterpriseNoticeViews|EnterpriseCompanyNotice|Aviso de registro devolvido e recusado, mais de uma página e troca de empresa
Contributors|ContributorsPage ContributorPortrait|ContributorCredits CommunitySafetyClient|Créditos, links e atribuição
DriverHub|ProfileTabViews DriverServerReportsView|DriverServerReports|Conferir receita e relatório com conta vinculada
DriverWork|DriverGpsControls DriverAccountingViews|DriverGpsDistance DriverAccounting|Turno manual, perda de sinal, tela bloqueada e parada
EnterpriseContext|EnterpriseHubViews EnterpriseTrackingView EnterprisePanelCard|EnterpriseAccessWire EnterpriseTrackingPolicy EnterpriseTrackingSession EnterpriseTrackingOperation EnterpriseTrackingSampler EnterpriseTrackingJournal EnterpriseTrackingDelivery EnterpriseTransport|Política da empresa, histórico privado e interrupções. Validar permissões e coleta no aparelho
EnterpriseInvitation|EnterpriseHubViews EnterprisePanelCard|EnterpriseAccessWire|Convite válido, usado, expirado e revogado. Pedido de piloto e consulta após aprovação
EnterpriseSync|EnterpriseSyncViews|EnterpriseTransport EnterpriseQueue|Falha de rede, ordem dos comandos, bloqueio e remoção
Expense|EnterpriseExpensesView|EnterpriseExpenseReview|Comprovante, correção e exclusão
Forum|ForumFeedView ForumFilterSheet|ForumJourneys ForumLive|Paginação, busca, escopo regional e reconexão
ForumDetail|ForumArticleView ForumConversationViews ForumComposer|ForumJourneys ForumLive|Respostas, reações, edição e exclusão pelo titular
ForumTopicForm|ForumTopicForm|ForumTopicCheck ForumJourneys|Nova publicação, moderação, revisão e conflito
Fueling|EnterpriseFuelingsView EnterpriseFuelingChangeViews|EnterpriseFueling|Autorização, registro, correção e cancelamento
Games|ArcadeGamesViews ArcadePlay|ArcadeGames|Controles, pausa, retomada e pontuação
Help|ProfileTabViews|PublicWebLinks|Ajuda, termos, privacidade e contato
History|AnpWeekViews|AnpOfficialRules|Série por cidade e produto, semanas faltantes
Home|ExploreTabViews HomeSavingsCard DriverEngagementViews|CitySavingsRule DetourSavings DriverEngagement PublicWebLinks|Tela pequena, texto grande, desvio, compartilhamento e link público
LedgerEntries|LedgerViews|LedgerModels LedgerMath|Cadastro, edição e exclusão sem perder centavos
LedgerSync|LedgerViews VehicleBackupSection|LedgerSync VehicleBackup DriverCloudVehicle|Duas contas e aparelhos, expiração, revogação e conflito
LocationPicker|ExploreTabViews|PortableLocation LocationSignals|Cidade manual, localização negada e mudança de cidade
Map|MapTabViews ActiveNavigationViews ActiveDriveView NavigationCoordinator EvCatalogViews EvCatalogModel|MapSearch NavigationGuidance GuidanceRecovery SavedMapStore EvTripPlanning|MapKit, pino ativo, recarga, desvio, retomada e voz
MapDownloads|OfflineNavigationViews|NavigationGuidance|Apple Maps com região baixada, em modo avião
MasterExplore|ExploreQuestionsViews|ExploreQuestions|Dúvidas com e sem semana ou cidade disponível
MissionsMap|MissionsMapView CommunityCoinsViews|CoinsModels CoinsRules|Missão mais próxima, lista, rota, dia cheio e próxima missão
MonthlyIndicators|LedgerViews LedgerMonthlyExportViews|LedgerLocalAnalysis LedgerServerAnalysis|Mês local, CSV individual e consolidado com expiração
MyAssets|EnterpriseAssetViews|EnterpriseFieldRecord|Ativos vinculados, medidor e fila
MyContributions|MyContributionsViews CommunityPublishingViews|ContributionFlow CommunityOutbox CommunityWriteWire|Histórico próprio, contagem e reenviar após falha
Notifications|NotificationsViews PersonalInboxView WeatherAlertViews DriverReminderViews AdvancedAlertsView|PersonalInbox WeatherAlert DriverReminders AdvancedAlerts|Permissão, notificação na tela bloqueada, toque, cancelamento e troca de conta
OccurrenceDetail|OccurrenceExplorerViews|OfficialQuality|Origem, data, abrangência e estabelecimento correto
OccurrenceExplorer|OccurrenceExplorerViews|OfficialQuality|Filtros e ausência de cobertura
Onboarding|OnboardingAndTermsViews DocumentReader|DomainAndFeatures PublishedDocuments|Primeiro uso, consentimento, cidade e recusa de permissões
OwnReimbursement|EnterpriseMemberViews EnterpriseMemberActions|EnterpriseReimbursement|Pagamento parcial e total, histórico e troca de empresa
Premium|PremiumPageViews PremiumCards PremiumStoreViews DriverEngagementViews RewardOfferCard RewardedAdPlayer|PremiumStoreBilling PremiumPresentation DriverEngagement AdReward|Recompensa opcional, confirmação do servidor, catálogo Apple, elegibilidade, compra pendente e recusa
PremiumManagement|PremiumPageViews PremiumStoreViews|PremiumStoreBilling|Restaurar, renovar, cancelar, reembolsar e trocar de conta
PriceSent|PriceSentView|CoinsModels CoinsRules ContributionFlow|Meta da cidade, moedas a liberar, visitas do mês e aviso tardio
Privacy|PrivacyPageViews TrainingConsentViews AccountExportViews DocumentReader|TrainingConsent AccountDataExport PublishedDocuments|Exportação parcial, revogação e exclusão
Profile|ProfileHomeView ProfileHeaderModel CommunityDriverViews DriverPhotoEditor|CommunityDriver DriverPhotoCrop OwnerDriverStore|Perfil público, foto removida e acesso de visitante
ProfileEdit|ProjectContributorViews|CommunitySafetyClient|Editar e reabrir perfil de colaborador
Quality|StationQualityViews|OfficialQuality|Amostra, fonte, data e falta de resultado
QualityReports|QualityReportViews StationQualityViews|QualityReports|Denúncia privada, histórico e isolamento do titular
Saved|SavedPlacesSheetView DriverReminderViews|SavedMapStore SavedMapFile DriverReminders|Favoritos, alerta Premium, importação e restauração
Settings|SettingsPageViews|DomainAndFeatures|Tema, idioma do sistema, rede, retenção e limpeza
StationClaim|StationBusinessProfileViews|StationRepresentation|Comprovante privado, titularidade e recusa do servidor
StationManagement|StationBusinessProfileViews|StationRepresentation|Revisão, resposta e perda da representação
StationPage|StationPageViews StationFeedbackCard|StationPageState StationFeedbackJourney|Fontes ANP e comunidade, preço vencido, avaliação e resposta
StationProfile|StationBusinessProfileViews|StationRepresentation|Página pública sem dados de representantes
Stations|StationsPageView|AnpOfficialRules DomainAndFeatures|Pesquisa, distância, falta de sinal e ordenação
SuggestStation|StationSuggestionViews|StationIntake|Sugestão, identificação fiscal, recibo e cancelamento
Trip|EnterpriseTripViews EnterpriseTripLifecycleViews|EnterpriseTripLifecycle EnterpriseRoutePlan|Missão, rota, pausa, ocorrência, retorno e encerramento
TripCalculator|TripCalculatorViews|RoadCostState RoadCostToll RoadCostData|Rota real com pedágios e conta Premium
Vehicle|VehicleEditorViews LedgerViews|VehicleEditing VehicleBackup|Limites, híbrido leve, elétrico, foto e alerta
WeekPicker|AnpWeekViews|AnpSurveyCatalog AnpXlsxImport|Importar, atualizar, cancelar e reabrir sem internet
"""

# Screens that the iPhone app does not have yet. A new one also goes to ROADMAP, iOS app.
ANDROID_ONLY = set()


def test_results(log):
    """Deduplicate Xcode's serial and parallel output. Preserve any failure after a retry."""
    rows = {}
    for line in log.splitlines():
        match = re.search(r"Test [Cc]ase '([^']+)' (passed|failed|skipped)\b", line)
        if match:
            label, result = match.groups()
            parts = re.split(r"[. ]+", label.strip("-[]()"))
            if len(parts) >= 2:
                suite, method = parts[-2:]
                rows.setdefault(suite, {}).setdefault(method, set()).add(result)
    return rows


def matrix():
    screens = {p.stem.removesuffix("Screen"): p for p in ANDROID.rglob("*Screen.kt")}
    flows = {}
    for line in FLOWS.strip().splitlines():
        screen, views, suites, acceptance = line.split("|")
        if screen in flows:
            raise ValueError(f"duplicate flow {screen}")
        paths = [SHELL / f"{v}.swift" for v in views.split()]
        tests = [TESTS / f"{s}Tests.swift" for s in suites.split() if s != "-"]
        for path in paths + tests:
            if not path.is_file():
                raise ValueError(f"missing source {path.name}")
        flows[screen] = (paths, tests, acceptance)
    return screens, flows


def outcomes(results, files):
    if not files:
        return "Sem suíte específica mapeada"
    names = {name for f in files for name in re.findall(r"class (\w+)\s*:\s*XCTestCase", f.read_text())}
    cases = [state for suite in names for state in results.get(suite, {}).values()]
    if not cases:
        return "Sem execução identificada"
    passed = sum(state == {"passed"} for state in cases)
    failed = sum("failed" in state for state in cases)
    skipped = sum("skipped" in state for state in cases)
    return f"Sucesso {passed} · Falha {failed} · Ignorados {skipped}"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--log", type=Path)
    parser.add_argument("--tested-revision")
    args = parser.parse_args()
    revision = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip()
    if args.log and args.tested_revision != revision:
        parser.error("Provide the exact full revision from the simulator run for this checkout")
    results = test_results(args.log.read_text(errors="replace") if args.log else "")
    screens, flows = matrix()

    def link(path):
        return f"[{path.stem}](https://github.com/AlexandreZanata/Abastevo/blob/{revision}/{path.relative_to(ROOT)})"

    print("# Abastevo para iOS · roteiro de equivalência\n")
    print(f"Revisão `{revision}`. {len(screens.keys() & flows.keys())} de {len(screens)} telas Android "
          "com nome Screen.kt têm uma referência em Swift. Há fluxos adicionais em diálogos, serviços e widgets.\n")
    print("Os resultados contam métodos das suítes relacionadas. Uma suíte pode aparecer em várias linhas. "
          "O vínculo entre arquivos e a passagem de testes não comprovam equivalência visual ou funcionamento em produção. "
          "A última coluna lista validações que exigem evidência própria.\n")
    print("| Android | Swift | Suítes | Resultado associado | Validação de ponta a ponta |")
    print("|---|---|---|---|---|")
    for key in sorted(set(screens) | set(flows)):
        paths, tests, acceptance = flows.get(key, ([], [], "Ainda não existe no iPhone" if key in ANDROID_ONLY else "Mapear os fluxos da tela"))
        android = link(screens[key]) if key in screens else f"{key} ausente"
        print(f"| {android} | {', '.join(map(link, paths)) or 'Sem vínculo'} | {', '.join(map(link, tests)) or '—'} "
              f"| {outcomes(results, tests)} | {acceptance} |")
    print("\n## Testes de interface\n")
    for method, states in sorted(results.get("FirstLaunchUITests", {}).items()):
        print(f"- {method} · {', '.join(sorted(states))}")
    if not results.get("FirstLaunchUITests"):
        print("Sem execução identificada.")


if __name__ == "__main__":
    main()
