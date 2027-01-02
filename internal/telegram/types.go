package telegram

import "strings"

// The parts of the API's objects that are used; the rest is not read.

// User is a person or a bot.
type User struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Username  string `json:"username"`
	Language  string `json:"language_code"`
	// of getMe
	CanManageBots bool `json:"can_manage_bots"`
}

// Name is the name they show.
func (u *User) Name() string { return strings.TrimSpace(u.FirstName + " " + u.LastName) }

// Chat is where a message is; Private: with one person.
type Chat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

func (c Chat) Private() bool { return c.Type == "private" }

// FileRef is a file in Telegram.
type FileRef struct {
	FileID   string   `json:"file_id"`
	Size     int64    `json:"file_size"`
	Width    int      `json:"width"`
	Height   int      `json:"height"`
	Duration int      `json:"duration"`
	Mime     string   `json:"mime_type"`
	Name     string   `json:"file_name"`
	Title    string   `json:"title"`
	Emoji    string   `json:"emoji"`
	Animated bool     `json:"is_animated"`
	IsVideo  bool     `json:"is_video"`
	Thumb    *FileRef `json:"thumbnail"`
}

// Message is a message of a chat.
type Message struct {
	ID       int64  `json:"message_id"`
	From     *User  `json:"from"`
	Chat     Chat   `json:"chat"`
	Date     int64  `json:"date"`
	EditDate int64  `json:"edit_date"`
	Text     string `json:"text"`
	Caption  string `json:"caption"`
	Reply    *struct {
		ID int64 `json:"message_id"`
	} `json:"reply_to_message"`

	Photo     []FileRef `json:"photo"`
	Voice     *FileRef  `json:"voice"`
	Audio     *FileRef  `json:"audio"`
	Video     *FileRef  `json:"video"`
	VideoNote *FileRef  `json:"video_note"`
	Animation *FileRef  `json:"animation"`
	Document  *FileRef  `json:"document"`
	Sticker   *FileRef  `json:"sticker"`
	Location  *struct {
		Lat float64 `json:"latitude"`
		Lng float64 `json:"longitude"`
	} `json:"location"`
	Venue *struct {
		Title   string `json:"title"`
		Address string `json:"address"`
	} `json:"venue"`
	Contact *struct {
		Phone     string `json:"phone_number"`
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
	} `json:"contact"`
	Dice *struct {
		Emoji string `json:"emoji"`
		Value int    `json:"value"`
	} `json:"dice"`
	Poll *struct {
		Question string `json:"question"`
	} `json:"poll"`
	WriteAccess *struct {
		Inviter *User `json:"inviter"`
	} `json:"write_access_allowed"`
	ManagedBot *struct {
		Bot User `json:"bot"`
	} `json:"managed_bot_created"`
}

// Update is one thing that happened at a bot.
type Update struct {
	ID       int64    `json:"update_id"`
	Message  *Message `json:"message"`
	Edited   *Message `json:"edited_message"`
	MyMember *struct {
		Chat Chat `json:"chat"`
		From User `json:"from"`
		New  struct {
			Status string `json:"status"`
		} `json:"new_chat_member"`
	} `json:"my_chat_member"`
	ManagedBot *struct {
		User User `json:"user"`
		Bot  User `json:"bot"`
	} `json:"managed_bot"`
}

// Webhook is how a bot's messages are sent on.
type Webhook struct {
	URL       string `json:"url"`
	Pending   int    `json:"pending_update_count"`
	LastError string `json:"last_error_message"`
}
