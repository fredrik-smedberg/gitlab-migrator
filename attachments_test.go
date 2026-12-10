package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

const testUploadBase = "https://gitlab.example.com/group/project"

func fakeResolver(known map[string][2]string) attachmentResolver {
	return func(_ context.Context, secret, filename string) (string, string, bool) {
		v, ok := known[secret+"/"+filename]
		return v[0], v[1], ok
	}
}

func TestRewriteAttachmentLinks(t *testing.T) {
	const img = "84fc902dd5199b620b66a0450e5fbd55"
	const vid = "0bb9ab242011ef8b43b1de0d39e4141a"
	const txt = "01ed1e73d93532e653613baa3d0e4641"
	resolve := fakeResolver(map[string][2]string{
		img + "/image.png":     {"https://github.com/user-attachments/assets/aaa", "image/png"},
		img + "/My%20shot.png": {"https://github.com/user-attachments/assets/bbb", "image/png"},
		vid + "/clip.mp4":      {"https://github.com/user-attachments/assets/ccc", "video/mp4"},
	})

	tests := []struct {
		name, in, want string
	}{
		{
			name: "image with size",
			in:   "Before:\n![image.png](/uploads/" + img + "/image.png){width=571 height=600}\nafter",
			want: "Before:\n<img src=\"https://github.com/user-attachments/assets/aaa\" alt=\"image.png\" width=\"571\" height=\"600\">\nafter",
		},
		{
			name: "image without size",
			in:   "![image.png](/uploads/" + img + "/image.png)",
			want: "![image.png](https://github.com/user-attachments/assets/aaa)",
		},
		{
			name: "absolute link of the same project, escaped name, quoted width",
			in:   "![a <b>](" + testUploadBase + "/uploads/" + img + "/My%20shot.png){width=\"50%\"}",
			want: "<img src=\"https://github.com/user-attachments/assets/bbb\" alt=\"a &lt;b&gt;\" width=\"50%\">",
		},
		{
			name: "plain link to an image",
			in:   "see [image.png](/uploads/" + img + "/image.png)",
			want: "see [image.png](https://github.com/user-attachments/assets/aaa)",
		},
		{
			name: "video",
			in:   "![clip](/uploads/" + vid + "/clip.mp4)",
			want: "\nhttps://github.com/user-attachments/assets/ccc\n",
		},
		{
			name: "file GitHub cannot host keeps an absolute GitLab link",
			in:   "[gsat15_tests.txt](/uploads/" + txt + "/gsat15_tests.txt)",
			want: "[gsat15_tests.txt](" + testUploadBase + "/uploads/" + txt + "/gsat15_tests.txt)",
		},
		{
			name: "image that could not be uploaded drops the size block",
			in:   "![x](/uploads/" + txt + "/x.png){width=10}",
			want: "![x](" + testUploadBase + "/uploads/" + txt + "/x.png)",
		},
		{
			name: "upload of another project is left alone",
			in:   "![x](https://gitlab.example.com/other/repo/uploads/" + img + "/image.png)",
			want: "![x](https://gitlab.example.com/other/repo/uploads/" + img + "/image.png)",
		},
		{
			name: "text without uploads",
			in:   "nothing to see in /tmp/uploads",
			want: "nothing to see in /tmp/uploads",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rewriteAttachmentLinks(context.Background(), tt.in, testUploadBase, resolve); got != tt.want {
				t.Errorf("got\n%q\nwant\n%q", got, tt.want)
			}
		})
	}
}

func TestAttachmentStoreSurvivesReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "attachments.json")

	s, err := loadAttachmentStore(path)
	if err != nil {
		t.Fatal(err)
	}
	key := attachmentKey("org/repo", "84FC902DD5199B620B66A0450E5FBD55", "image.png")
	if err := s.put(key, "https://github.com/user-attachments/assets/aaa"); err != nil {
		t.Fatal(err)
	}

	again, err := loadAttachmentStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := again.get(attachmentKey("org/repo", "84fc902dd5199b620b66a0450e5fbd55", "image.png")); !ok || got != "https://github.com/user-attachments/assets/aaa" {
		t.Fatalf("got %q, %v", got, ok)
	}
	if _, ok := again.get(attachmentKey("org/other", "84fc902dd5199b620b66a0450e5fbd55", "image.png")); ok {
		t.Fatal("an upload must not be reused for another repository")
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("temporary file left behind")
	}
}

func TestLoadAttachmentStoreRejectsBrokenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "attachments.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadAttachmentStore(path); err == nil {
		t.Fatal("want an error for a broken file")
	}
}
