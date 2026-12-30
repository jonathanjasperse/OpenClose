// A picture from a chat, shown whole. A swipe, the arrows at the top and the
// arrow keys of a keyboard go through the others in the chat.
import { IClose, IDownload } from "../components/Icons";
import { useTurn, type ChatPicture } from "../lib/pictures";
import { call } from "./bridge";
import { Left, Right } from "./parts";
import { Picture } from "./Picture";
import { imageURL } from "./Thread";

export function ChatPhoto({pic,list,open,close}:{pic:ChatPicture; list:ChatPicture[]; open:(p:ChatPicture)=>void; close:()=>void}) {
  const {at,turn}=useTurn(list,pic.id,imageURL,open);
  const last=turn(-1), next=turn(1);
  return <div className="photo">
    <div className="line"><button aria-label="Close picture" onClick={close}><IClose size={23}/></button>
      {at>=0 && list.length>1 && <div className="turn">
        <button aria-label="Previous picture" disabled={!last} onClick={last}><Left/></button>
        <span aria-live="polite">{at+1} of {list.length}</span>
        <button aria-label="Next picture" disabled={!next} onClick={next}><Right/></button>
      </div>}
      <button aria-label="Save picture" onClick={()=>void call("save",pic)}><IDownload size={23}/></button></div>
    <Picture key={pic.id} src={imageURL(pic.id)} name={pic.caption||pic.name} away={close} turn={list.length>1?turn:undefined}
      failed={<p>This picture can’t be shown. Check that your computer is connected and try again.</p>}/>
    {pic.caption && <p>{pic.caption}</p>}
  </div>;
}
