// The window the end-to-end tests of app control work.
using System; using System.Drawing; using System.Windows.Forms; using System.Reflection;
[assembly: AssemblyTitle("Apps Test Window")]
class P { [STAThread] static void Main() {
 Application.EnableVisualStyles();
 var f = new Form{Text="Orders", Width=520, Height=420};
 var name = new TextBox{Name="n", AccessibleName="Customer", Left=20, Top=40, Width=200};
 var secret = new TextBox{AccessibleName="Secret", Left=20, Top=70, Width=200, UseSystemPasswordChar=true, Text="hush"};
 var memo = new TextBox{AccessibleName="Remarks", Left=20, Top=100, Width=300, Height=80, Multiline=true, Text="Keep this."};
 var gift = new CheckBox{Text="Gift wrap", Left=20, Top=190, Width=120};
 var said = new Label{Text="Nothing yet", Left=20, Top=250, Width=400};
 var b = new Button{Text="Order", Left=20, Top=215}; b.Click += (s,e) => said.Text = "Ordered for " + name.Text + (gift.Checked ? " as a gift" : "");
 var ask = new Button{Text="Ask", Left=120, Top=215}; ask.Click += (s,e) => MessageBox.Show(f, "Really?", "Question");
 var spot = new Panel{Left=350, Top=100, Width=100, Height=80, BackColor=Color.Red}; spot.Click += (s,e) => said.Text = "Red clicked";
 var m = new MenuStrip(); var file = new ToolStripMenuItem("File"); file.DropDownItems.Add("Reset", null, (s,e) => said.Text = "Reset done"); m.Items.Add(file);
 f.Controls.AddRange(new Control[]{name, secret, memo, gift, b, ask, said, spot, m}); f.MainMenuStrip = m; Application.Run(f); } }
