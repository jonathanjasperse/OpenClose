import { useEffect, useRef, type ReactNode } from "react";
import { drawWind } from "../lib/artwind";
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

/** The app's name in art form for the top of the start screens, as a tree in
 *  an autumn wind. The text itself is unseen and gives the drawing its size. */
export function ArtTitle() {
  const letters = useRef<HTMLSpanElement>(null);
  const canvas = useRef<HTMLCanvasElement>(null);
  useEffect(() => drawWind(canvas.current!, letters.current!, OPENCLOSE_ART), []);
  return (
    <h1 className="ascii-title" role="img" aria-label="OpenClose">
      <span ref={letters}>{OPENCLOSE_ART}</span>
      <canvas ref={canvas} />
    </h1>
  );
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
