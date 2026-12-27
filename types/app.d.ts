/* State the front end keeps while it runs (web/js/state.js). */

/** Filter "In der Nähe". */
interface NearState {
  /** km, 0 = any distance */
  radius: number;
  sort: boolean;
  /** the list of places by distance */
  places: boolean;
  /** km around the position for the list of places, 0 = any distance */
  placeRadius: number;
  origin: import("../web/js/lib/distance.js").Coords | null;
  locating: boolean;
  message: string;
}

interface AppState {
  events: CalendarEvent[];
  byId: Map<string, CalendarEvent>;
  aliasOf: Map<string, string>;
  generatedAt: Date | null;
  categories: Category[];
  categoryIcons: Map<string, string[]>;
  categoryGroup: Map<string, string>;
  groupMembers: Map<string, Category[]>;
  places: Place[];
  placeTypes: PlaceType[];
  placeById: Map<string, Place>;
  placeTypeIcons: Map<string, string[]>;
  holidays: Set<string>;
  sources: Map<string, SourceInfo>;
  site: SiteConfig;
  placesFailed: boolean;

  search: string;
  searchField: import("../web/js/lib/search.js").SearchField;
  categoriesOn: Set<string>;
  attrsOn: Set<import("../web/js/lib/filter.js").Attribute>;
  period: import("../web/js/lib/dates.js").Period;
  days: number;
  anchor: string;
  freeFrom: string;
  near: NearState;
  /** Id of the place whose events the list shows, "" = all. */
  placeFilter: string;
  savedBy: SavedFilters;
  placeType: string;
  placeSearch: string;
  /** What the places must have, chosen by a command. */
  placeFeatures: Set<import("../web/js/lib/filter.js").Attribute>;
  /** Days on which the places must be open, "" = any. */
  placeDate: import("../web/js/lib/dates.js").DateName | "";
  /** Whether places without hours are listed although a date is chosen. */
  showUnknownHours: boolean;

  view: import("../web/js/lib/route.js").View;
  placeId: string;
  detailId: string;
  detailFrom: import("../web/js/lib/route.js").View;
  openedId: string;
  cameFromList: boolean;
  openedFromStrip: boolean;
  cameFromPlaces: boolean;
  missing: import("../web/js/lib/route.js").View;
}

/** What a command chose for the saved events; the list has its own filters. */
interface SavedFilters {
  categoriesOn: Set<string>;
  attrsOn: Set<import("../web/js/lib/filter.js").Attribute>;
  radius: number;
  date: import("../web/js/lib/dates.js").DateName | "";
}

/** Elements of index.html that stay as long as the page. */
interface AppElements {
  header: HTMLElement;
  main: HTMLElement;
  footer: HTMLElement;
  toolbar: HTMLElement;
  filterPanel: HTMLElement;
  filterSidebar: HTMLElement;
  longStrip: HTMLElement;
  activeFilters: HTMLElement;
  categoryMenu: HTMLElement;
  quickFilters: HTMLElement;
  dateNav: HTMLElement;
  searchToggle: HTMLButtonElement;
  searchBar: HTMLElement;
  searchInput: HTMLInputElement;
  resultCount: HTMLElement;
  groups: HTMLElement;
  empty: HTMLElement;
  listHeading: HTMLElement;
  viewList: HTMLElement;
  viewDetail: HTMLElement;
  viewAbout: HTMLElement;
  viewPlaces: HTMLElement;
  viewPlace: HTMLElement;
  viewMissing: HTMLElement;
  copyNotice: HTMLElement;
  navPlaces: HTMLElement;
  appNav: HTMLElement;
  navItems: NodeListOf<HTMLElement>;
  savedCount: HTMLElement;
  // Added by ui/filter-panel.js, ui/filter-sheet.js and ui/toolbar.js when they build their parts.
  searchClear: HTMLElement;
  dateText: HTMLElement;
  dateBox: HTMLElement;
  filterSheet: HTMLDialogElement;
  periodSwitch: HTMLFieldSetElement;
  periodFrom: HTMLInputElement;
  periodTo: HTMLInputElement;
  filterToggle: HTMLButtonElement;
  filterCount: HTMLElement;
}
