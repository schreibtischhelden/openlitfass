/* Shapes of the data the front end reads, as build-site and fetch write them
   (backend/internal: model, writer, places, categories, instance, site).
   Keep them in sync with the Go side. Only types, never loaded by a page. */

/** model.Location */
interface EventLocation {
  name: string;
  address?: string;
  lat?: number;
  lng?: number;
}

/** model.Price */
interface Price {
  free: boolean;
  amount: number | null;
  advance?: number;
  door?: number;
}

/** model.Event, one entry of "events" in data/events.json */
interface CalendarEvent {
  id: string;
  title: string;
  description: string;
  category: string;
  categories?: string[];
  /** YYYY-MM-DD, time zone of the instance */
  date: string;
  /** HH:MM, "" for an all-day event */
  startTime: string;
  endTime: string;
  /** Minutes an event without an end is taken to last, never shown. */
  assumedDuration?: number;
  /** Show the start plus assumedDuration as the end. */
  showEstimatedEnd?: boolean;
  location: EventLocation;
  price: Price;
  organizer?: string;
  url?: string;
  image?: string;
  source?: string;
  sources?: string[];
  aliases?: string[];
  /** Tag of the texts; missing: that of the content of the instance */
  language?: string;
  descriptionLanguage?: string;
  ticketRequired: boolean;
  registrationRequired: boolean;
  familyFriendly: boolean;
  cancelled: boolean;
  postponed?: boolean;
  soldOut?: boolean;
  place?: string;
  placeId?: string;
  imported?: boolean;
  /** Fields whose text comes from data/translations.<language>.json, set by js/lib/translations.js. */
  translated?: string[];
  /** The event as events.json has it, only with "translated". */
  original?: CalendarEvent;
}

/** writer.Output, data/events.json */
interface EventsFile {
  format?: number;
  generatedAt?: string;
  events: CalendarEvent[] | null;
}

/** categories.Entry, data/categories.json */
interface Category {
  name: string;
  icon: string[];
  group?: string;
  familyFriendly?: boolean;
}

/** writer.SourceInfo, data/sources.json */
interface SourceInfo {
  name: string;
  label: string;
  homepage?: string;
  lastSuccess?: string;
}

/** openinghours.DateRange: yearly range of days as month * 100 + day */
interface DateRange {
  year?: number;
  from: number;
  to: number;
}

/** openinghours.Span: minutes after midnight, end > 1440 past midnight */
interface Span {
  start: number;
  end: number;
}

/** openinghours.Rule */
interface HoursRule {
  dates?: DateRange[];
  /** 0 = Monday */
  days?: number[];
  ph?: boolean;
  times?: Span[];
  off?: boolean;
  unknown?: boolean;
  additional?: boolean;
  comment?: string;
}

/** openinghours.Period */
interface HoursPeriod {
  title?: string;
  dates?: DateRange[];
  rows: { days?: string; times: string }[];
}

/** places.Origin */
interface Origin {
  name: string;
  url?: string;
  checked?: string;
  unconfirmed?: boolean;
}

/** places.Place */
interface Place {
  id: string;
  name: string;
  type: string;
  description?: string;
  address?: string;
  lat?: number;
  lon?: number;
  url?: string;
  openingHours?: string;
  season?: string;
  match?: string[];
  /** places.Place.Features; its events have them already. */
  features?: import("../web/js/lib/filter.js").Attribute[];
  refs?: string[];
  hours?: string;
  origin?: Record<string, Origin>;
  hoursRules?: HoursRule[];
  hoursView?: HoursPeriod[];
  /** hoursView in further interface languages, by language. */
  hoursViews?: Record<string, HoursPeriod[]>;
  /** As in CalendarEvent. */
  translated?: string[];
  original?: Place;
}

/** places.Type */
interface PlaceType {
  name: string;
  icon: string[];
}

/** places.File, data/places.json */
interface PlacesFile {
  types?: PlaceType[];
  places?: Place[];
  holidayDates?: string[];
}

/** site.publicTranslations, data/translations.<language>.json: texts by id, then by field */
interface TranslationsFile {
  format?: number;
  language?: string;
  events?: Record<string, Record<string, string>>;
  places?: Record<string, Record<string, string>>;
}

/** data/site.json: the parts of instance.json the front end reads, plus what
    build-site adds (site.siteJSON). */
interface SiteConfig {
  name?: string;
  title?: string;
  description?: string;
  translations?: Record<string, { title?: string, description?: string }>;
  about?: string;
  baseUrl?: string;
  timezone?: string;
  language?: string;
  imprintUrl?: string;
  privacyUrl?: string;
  submitUrl?: string;
  issuesUrl?: string;
  version?: string;
  feeds?: import("../web/js/lib/feeds.js").Feeds;
}
