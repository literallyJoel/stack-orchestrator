package compose

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Images returns the image each service the stack builds runs now, by image
// ID, for the services with a running container. Services that use an image
// they do not build are left out: their images are not the stack's own.
func Images(ctx context.Context, st Project) (map[string]string, error) {
	built, err := builtImages(ctx, st)
	if err != nil {
		return nil, err
	}
	out, err := st.servicePS(ctx, "--quiet")
	if err != nil {
		return nil, err
	}
	images := map[string]string{}
	ids := strings.Fields(out)
	if len(ids) == 0 {
		return images, nil
	}
	format := `{{index .Config.Labels "com.docker.compose.service"}} {{.Image}}`
	lines, err := st.Docker(ctx, append([]string{"inspect", "--format", format}, ids...)...)
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(strings.TrimSpace(lines), "\n") {
		service, image, _ := strings.Cut(line, " ")
		if _, ok := built[service]; ok {
			images[service] = image
		}
	}
	return images, nil
}

// TagImages gives each image, by service, the name of the service's image
// with tag in place of its own, or the name itself when tag is "", so that up
// then runs it. Each service must be one the stack builds.
func TagImages(ctx context.Context, st Project, images map[string]string, tag string, log func(string)) error {
	built, err := builtImages(ctx, st)
	if err != nil {
		return err
	}
	for _, service := range slices.Sorted(maps.Keys(images)) {
		name, ok := built[service]
		if !ok {
			return fmt.Errorf("the stack does not build an image for %s", service)
		}
		if tag != "" {
			name = repository(name) + ":" + tag
		}
		if err := st.dockerJob("image", "tag", images[service], name)(ctx, log); err != nil {
			return err
		}
	}
	return nil
}

// builtImages maps each service the stack builds to the name of its image:
// the one its configuration sets, or else the one Compose gives it.
func builtImages(ctx context.Context, st Project) (map[string]string, error) {
	services, err := Services(ctx, st)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, sv := range services {
		if sv.Context == "" {
			continue
		}
		names[sv.Name] = sv.Image
		if sv.Image == "" {
			names[sv.Name] = st.Name + "-" + sv.Name
		}
	}
	return names, nil
}

// repository is an image name without its tag. A registry's port is not a tag.
func repository(name string) string {
	if i := strings.LastIndex(name, ":"); i > strings.LastIndex(name, "/") {
		return name[:i]
	}
	return name
}
