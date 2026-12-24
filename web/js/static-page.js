/* openLitfass – entry of the static event and place pages
   (templates/event.html, place.html): map, image and share button. */
import { mountImages } from "./ui/image.js";
import { mountMaps } from "./ui/map.js";
import { mountShareButton } from "./ui/share-button.js";

mountMaps(document);
mountImages(document);
mountShareButton();
