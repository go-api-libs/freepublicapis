/*
Package jsonutil reads and writes Go types in the form an API or a file has them in, where
[encoding/json/v2] has another or none: a [url.URL] as a string, a [time.Time] as unix time,
a [time.Duration] as a number of seconds.

Each function handles one type in one form. Its name says which: DurationMarshalIntSeconds
writes a duration as an integer of seconds. Pass it to [json.MarshalToFunc] or
[json.UnmarshalFromFunc], and the result to [json.WithMarshalers] or
[json.WithUnmarshalers]; no type of your own is needed. A function whose name ends in For
takes the names of the object members it is for, and leaves all others alone.

[ReadFile] and [WriteFile] read and write a JSON file in one call.
*/
package jsonutil
