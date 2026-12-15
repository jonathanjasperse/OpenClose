import type { ReactNode } from "react";
import { GlowCard } from "./Glow";
import { ICode, IGlobe, ISheet } from "./Icons";

export interface Suggestion {
  icon: ReactNode;
  title: string;
  desc: string;
  text: string;
  web?: boolean;
  sheet?: boolean;
  /** Opens coding mode instead of filling in the message. */
  code?: boolean;
}

export const SUGGESTIONS: Suggestion[] = [
  {
    icon: <ISheet size={22} />, title: "Make a spreadsheet", desc: "Budgets, schedules, trackers",
    text: "Make a spreadsheet to track my monthly budget with income, expenses and totals.", sheet: true,
  },
  {
    icon: <IGlobe size={22} />, title: "Research a topic", desc: "Searches the web and cites sources",
    text: "What are the latest recommendations on ", web: true,
  },
  {
    icon: <ICode size={22} />, title: "Code", desc: "Build or fix a project in a folder",
    text: "", code: true,
  },
];

/** The coding screen's title: <OPENCLOSE/> drawn in tall, slanted, shaded
 *  text characters, densest in the middle of each stroke. */
export const OPENCLOSE_ART = [
  "                     -===+===        =========-       ==========-  -====        -====       -=======-   =-===           =======-          ===+===-    -==========              -===-",
  "                   ==+######+=       -+#*#####*=-    -=+#*###**=-  ==***=      -=**+-    --=+##%%%*=-   =+**-         ==*######+=-      =+*#####*+=   =+##*#*#**=             -+**=-",
  "                  =+*#%%%%%%#+=     -=*####*%%%#+=   -+#%%####+-   =*#%*+-     -+**=    -=+#%%%%%#*+-  -=*#+=        -+*#%%#%%%%*==    =+###*****+-   =*#%%%%#*+=            -+**+-",
  "                 =+#%**+=+*#%#+=    -+*#+====*%#*=   -+#*+==++=-   =*#%%+=-    =+*+=   -+*%%#+++=++=   -+#*+-       =+#%#++++*#%#*=   -=*#*+---===    =+#*+=====-            -**+=",
  "          -=    -+*%*+=   -+#%*=-   =+**=-  -=*#+=   =+#*-        -=*%%%#+=    =+#+-  -=*%#+==    --   -+#*=       -+*%#+=   -+*%*+-  =+##+-         -=*#+=                 -+#*=    -=",
  "       --=+=    =*##+-     =*#*+-   =*#+=    =*#*=  -=**+-        -+#%###*=-  -=**=-  -*##+=           =+#+=       =+##+=     =*##+=  -=*%*=-        -+#*+-                =+**=-    -+==-",
  "     ==+***=   -+*#*=      =+#*+=  -=*#+=   -=##*-  -+##+======   =+**==+#*=- -+**=  -=*%*=-          -=*#+-      -=*#*=-     =+##+=  -=*%#*+=-      =+##+=====-          -+**+-     -+**+===",
  "  -=++*++=-    -+##+-      =+##+-  =+*#+=-==+*#*+-  =+#%%%##*==   =*#+=-=**+- -+*+=  -=*#+=           =+**=-      -+##+-      =+#*+=   =+#%%#*+=     =*#%%###*=-          =+*+-       -==++*++=",
  "-++*++=-       =+##+-      =+#*=-  -+#%##*####*+-   -+#%####*=-  -=**=- -+##==-+#+-  -+*#+-           -+*+=       =+##+=      =+##=-    =+*#%%#+=   -=*%%####+=          =+#*=           -==++++=",
  "-++--          -+*#+-     -=*#+=   =+#%#####*+=-   -=*#+======   =+**=   =*#*+*#*=-  -+##+-           =+#*=       -+*#+-      =*#*=-     -=++%#*=-  -=##+=====-         ==**=-              -=++-",
  "-+*++=-        -+##+-     -+##+-   =+#*==-==--     -+##=-        =+#+=   -+*%%%#*=   =+##+=          -+*#+-       -+##+-     =+##*=        -=*##+-  -+#*=-              =**+=             ==+*+=-",
  " -==++*==-     -=*%*==   -+*#*=-  -=#*+=           =+#*+-        -+*+-    =+*%%#+=   -+*%#*=-    =   -+**==       -=*#*==   -+*#*=-  --     -+##+-  =*#+=              -+#+=          -==++*+==",
  "    ==++**+=    =*#%**+=+*#%#+-   =+#*=-           =+##+=+=+=-  -=**+-     =+#%#+=    -*#%#*+==++=   -+##*======-  =+#%#*++++###+-   =+=-====*%*=- -=*##++=++=-       -+#*=-         -+**+=--",
  "       -=++=    -=+#%%##%%#*+-    =+#*=           -=*%%%%%%**-  -=**=      -=*##+-    -=+#%%%%%#+=   =*#%%#%%#+-    =+#%%%%%%#*=-    =+##*+##%#+-  -=#%%%###*+-      -+**+-          -+===",
  "         -==     -=+*#%##*+=-     =+*+=           -=+**#*#**+-  =+*+-       -+#*=-     -=+*#####=-  -=*#####**+-     -=*#%%#*+=-    -=*##%###++-   -+*#*##*#*=-      -*#*=           =-",
  "                   --=====-       =----           ---==-==---   ====-        ----        -=====-=   --=-====----      ====+==-        -======-     -=----=-==-      -+#+=",
].join("\n");

/** A heading's text with a light that sweeps across it now and then. */
export function Glint({ text }: { text: string }) {
  return <span className="glint">{text}<span className="glint-light" aria-hidden="true">{text}</span></span>;
}

/** The app's name in art form, with the glint, for the top of the start screens. */
export function ArtTitle() {
  return <h1 className="ascii-title" role="img" aria-label="OpenClose"><Glint text={OPENCLOSE_ART} /></h1>;
}

/** Start screen when at least one model is installed. */
export function Home({ onPick, children }: { onPick: (s: Suggestion) => void; children: ReactNode }) {
  return (
    <div className="home fade-in">
      <ArtTitle />
      <div className="suggestions">
        {SUGGESTIONS.map((s) => (
          <GlowCard key={s.title} className="suggestion" onClick={() => onPick(s)}>
            <span className="ico">{s.icon}</span>
            <div className="title">{s.title}</div>
            <div className="desc">{s.desc}</div>
          </GlowCard>
        ))}
      </div>
      {children}
    </div>
  );
}
