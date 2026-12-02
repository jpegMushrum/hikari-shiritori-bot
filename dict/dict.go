package dict

// Match is empty when there is no exact form. A matched form can lack a noun sense.
type Match struct {
	Word       string
	Reading    string
	IsNoun     bool
	Definition string
}

type Dictionary interface {
	Search(key string) (Match, error)
	Repr() string
}
