// Package env (environment) groups functionality related for environments' configuration
package env

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/go-git/go-git/v5"
	gitConfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/storage/memory"
	"go.opentelemetry.io/otel"
	otelCodes "go.opentelemetry.io/otel/codes"
	"infra-tools/fleet/config"
	"infra-tools/proto/fleet/rpc/controller"
	"strconv"
	"strings"
	txtTemplate "text/template"
	"time"
)

var templateFunctions = txtTemplate.FuncMap{
	"ToUpper": strings.ToUpper,
	"ToLower": strings.ToLower,
	"Join":    strings.Join,
}

type MsLaunchType string

const (
	MsLaunchTypePM2    MsLaunchType = "pm2"
	MsLaunchTypeDocker MsLaunchType = "docker"
)

type Builder struct {
	allMicroservices []string
	allChaincodes    []config.Chaincode
	webAppBuckets    map[string]config.WebAppBuckets
	githubToken      string
	awsProdConfig    aws.Config
}

type MsLaunchData struct {
	Name       string
	Tag        string
	LaunchType MsLaunchType
}

type CcVersion struct {
	Name string
	Tag  string
	Type string // either "branch" or "tag"
}

type TemplateData struct {
	SSHKey            string
	Mode              string
	BankWebAppBucket  string
	AdminWebAppBucket string
	InstanceID        string
	NotifyToken       string
	Provider          string
	Microservices     []*MsLaunchData
	ChaincodeVersions []*CcVersion
}

func NewBuilder(prodConfig aws.Config, ms []string, cc []config.Chaincode, webAppBuckets map[string]config.WebAppBuckets, token string) *Builder {
	return &Builder{
		awsProdConfig:    prodConfig,
		allMicroservices: ms,
		allChaincodes:    cc,
		webAppBuckets:    webAppBuckets,
		githubToken:      token,
	}
}

// RenderUserData builds UserData script for EC2 environment using provided template and parameters which include
// microservices config received from client (preset and specific versions)
func (b *Builder) RenderUserData(ctx context.Context, template string, templateData *TemplateData,
	msReq *controller.MicroservicesConfig, webApp string) (string, error) {
	spanCtx, span := otel.Tracer("fleet").Start(ctx, "env.RenderUserData")
	defer span.End()

	webAppBuckets, err := b.getWebAppBucket(webApp)
	if err != nil {
		span.AddEvent("fail to get web app bucket name from config")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		return "", err
	}
	templateData.BankWebAppBucket = webAppBuckets.Bank
	templateData.AdminWebAppBucket = webAppBuckets.Admin

	msTags, ccVersions, err := b.buildVersionConfig(spanCtx, msReq)
	if err != nil {
		span.AddEvent("fail to get version config")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		return "", err
	}
	templateData.Microservices = msTags
	templateData.ChaincodeVersions = ccVersions

	userDataString, err := RenderTemplate(template, templateData)
	if err != nil {
		span.AddEvent("fail to render UserData")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		return "", err
	}
	userData := base64.StdEncoding.EncodeToString([]byte(userDataString))
	span.SetStatus(otelCodes.Ok, "success")
	return userData, nil
}

func (b *Builder) getWebAppBucket(webApp string) (*config.WebAppBuckets, error) {
	if len(webApp) == 0 {
		webApp = "qa"
	}
	webAppBuckets, ok := b.webAppBuckets[webApp]
	if !ok {
		return nil, fmt.Errorf("web app buckets for key \"%s\" not found in config", webApp)
	}
	return &webAppBuckets, nil
}

// buildVersionConfig method returns slice of MsLaunchData's and slice of CcVersion's ready to use in UserData template
func (b *Builder) buildVersionConfig(ctx context.Context, msReq *controller.MicroservicesConfig) ([]*MsLaunchData, []*CcVersion, error) {
	spanCtx, span := otel.Tracer("fleet").Start(ctx, "env.buildVersionConfig")
	defer span.End()

	microserviceOverriders := msReq.GetOverrides()
	chaincodesVersions := msReq.GetChaincodeVersions()

	preset := msReq.GetPreset()
	msPreset, ccPreset, err := b.getPreset(spanCtx, preset)
	if err != nil {
		span.AddEvent("fail to get preset")
		span.RecordError(err)
		span.SetStatus(otelCodes.Error, "fail")
		return nil, nil, err
	}

	for _, ms := range msPreset {
		if val, ok := microserviceOverriders[strings.ToLower(ms.Name)]; ok { // ToLower needed because viper lowercases all names on client side
			if val.GetVersion() != "" {
				ms.Tag = val.GetVersion()

				if val.GetLaunchType() == "" {
					ms.LaunchType = b.resolveLaunchType(spanCtx, ms.Name, ms.Tag)
				}
			}
			if val.GetLaunchType() != "" {
				ms.LaunchType = MsLaunchType(val.GetLaunchType())
			}
		}
	}

	for _, cc := range ccPreset {
		if val, ok := chaincodesVersions[strings.ToLower(cc.Name)]; ok { // ToLower needed because viper lowercases all names on client side
			cc.Tag = val.GetTag()
			cc.Type = val.GetType()
		}
	}

	span.SetStatus(otelCodes.Ok, "success")
	return msPreset, ccPreset, nil
}

// fillMsPreset method fills a microservices preset with the same tag for all microservices
func (b *Builder) fillMsPreset(tag string, launchType MsLaunchType) []*MsLaunchData {
	var s []*MsLaunchData
	for _, ms := range b.allMicroservices {
		s = append(s, &MsLaunchData{
			Name:       ms,
			Tag:        tag,
			LaunchType: launchType,
		})
	}
	return s
}

// fillLaunchType method fills a microservices launch data slice with a certain launch type
func (b *Builder) fillLaunchType(ms []*MsLaunchData, launchType MsLaunchType) {
	for _, ms := range ms {
		ms.LaunchType = launchType
	}
}

// fillCcPreset method fills a chaincodes preset with the same tag and type for all chaincodes
func (b *Builder) fillCcPreset(tag string, _type string) []*CcVersion {
	var s []*CcVersion
	for _, cc := range b.allChaincodes {
		s = append(s, &CcVersion{
			Name: cc.Name,
			Tag:  tag,
			Type: _type,
		})
	}
	return s
}

// getLatestVersionedMs method gets latest semantically tagged version of each microservice
func (b *Builder) getLatestVersionedMs(ctx context.Context) ([]*MsLaunchData, error) {
	svc := ecr.NewFromConfig(b.awsProdConfig)
	var s []*MsLaunchData
	for _, ms := range b.allMicroservices {
		latest, err := getLatestEcrRepoTag(ctx, svc, ms)
		if err != nil {
			return nil, err
		}
		s = append(s, &MsLaunchData{
			Name:       ms,
			Tag:        latest,
			LaunchType: MsLaunchTypeDocker,
		})
	}
	return s, nil
}

// resolveLaunchType method checks if tag exists in ECR and returns either docker or PM2 launch type depending on that
func (b *Builder) resolveLaunchType(ctx context.Context, repoName, tag string) MsLaunchType {
	svc := ecr.NewFromConfig(b.awsProdConfig)
	registry := "859852753396"
	imgs, err := svc.DescribeImages(ctx, &ecr.DescribeImagesInput{
		RegistryId:     &registry,
		RepositoryName: &repoName,
		ImageIds: []types.ImageIdentifier{
			{
				ImageTag: &tag,
			},
		},
	})
	if err != nil || len(imgs.ImageDetails) == 0 {
		return MsLaunchTypePM2
	}
	return MsLaunchTypeDocker
}

// getLatestVersionedCc method gets latest semantically tagged version of each chaincode
func (b *Builder) getLatestVersionedCc(ctx context.Context) ([]*CcVersion, error) {
	var s []*CcVersion
	for _, cc := range b.allChaincodes {
		latest, err := getLatestGitRepoTag(ctx, b.githubToken, cc.Repo)
		if err != nil {
			return nil, err
		}
		s = append(s, &CcVersion{
			Name: cc.Name,
			Tag:  latest,
			Type: "tag",
		})
	}
	return s, nil
}

// getMsVersions method assumes a role in prod account and then gets -msVersions parameter from paramterer store
func (b *Builder) getMsVersions(ctx context.Context, clusterName string) ([]*MsLaunchData, []*CcVersion, error) {
	var ms []*MsLaunchData
	var ccs []*CcVersion

	svc := ssm.NewFromConfig(b.awsProdConfig)
	parameterName := fmt.Sprintf("%s-msVersions", clusterName)

	res, err := svc.GetParameter(ctx, &ssm.GetParameterInput{
		Name: &parameterName,
	})
	if err != nil {
		return nil, nil, err
	}

	var msVersions map[string]string
	err = json.Unmarshal([]byte(*res.Parameter.Value), &msVersions)
	if err != nil {
		return nil, nil, err
	}

	for _, cc := range b.allChaincodes {
		if val, ok := msVersions[cc.MsVersionsKey]; ok {
			ccs = append(ccs, &CcVersion{
				Name: cc.Name,
				Tag:  val,
				Type: "tag",
			})
		}
	}

	if val, ok := msVersions["dvs1"]; ok {
		msVersions["dvs"] = val // special case for dvs
	}

	ms = mapToSliceOfMsTag(msVersions)
	b.fillLaunchType(ms, MsLaunchTypeDocker)
	return ms, ccs, nil
}

// getPreset method gets preset values based on the name of preset (rc, qa/latest, versioned, cluster name)
func (b *Builder) getPreset(ctx context.Context, name string) ([]*MsLaunchData, []*CcVersion, error) {
	var ms []*MsLaunchData
	var cc []*CcVersion
	var err error
	switch name {
	case "rc":
		{
			ms = b.fillMsPreset("rc", MsLaunchTypeDocker)
			cc = b.fillCcPreset("release-candidate", "branch")
		}
	case "", "qa", "latest":
		{
			ms = b.fillMsPreset("latest", MsLaunchTypeDocker)
			cc = b.fillCcPreset("master", "branch")
		}
	case "versioned":
		{
			ms, err = b.getLatestVersionedMs(ctx)
			if err != nil {
				return nil, nil, err
			}
			cc, err = b.getLatestVersionedCc(ctx)
			if err != nil {
				return nil, nil, err
			}
		}
	default:
		{
			ms, cc, err = b.getMsVersions(ctx, name)
			if err != nil {
				return nil, nil, err
			}
		}
	}
	return ms, cc, err
}

func RenderTemplate(template string, data interface{}) (string, error) {
	t, err := txtTemplate.New("sometemplate").Funcs(templateFunctions).Parse(template)
	if err != nil {
		return "", err
	}
	var rendered bytes.Buffer
	err = t.Execute(&rendered, data)
	if err != nil {
		return "", err
	}
	return rendered.String(), err
}

// mapToSliceOfMsTag function creates a slice of MsLaunchData instances from a map of names to versions (needed for templating)
func mapToSliceOfMsTag(m map[string]string) []*MsLaunchData {
	var s []*MsLaunchData
	for key, value := range m {
		s = append(s, &MsLaunchData{
			Name: key,
			Tag:  value,
		})
	}
	return s
}

// recursiveTagLess function compares each part of a semantic tag
func recursiveTagLess(partsOne, partsTwo []string) bool {
	if len(partsOne) == 0 {
		return true
	}
	if len(partsTwo) == 0 {
		return false
	}
	partOne, err := strconv.Atoi(partsOne[0])
	if err != nil {
		return true
	}
	partTwo, err := strconv.Atoi(partsTwo[0])
	if err != nil {
		return false
	}

	if partOne < partTwo {
		return true
	} else if partOne > partTwo {
		return false
	}

	return recursiveTagLess(partsOne[1:], partsTwo[1:])
}

// tagLess function compares two semantic tags (e.g. v1.2.3) and returns if the first one is smaller than second
func tagLess(tagOne, tagTwo string) bool {
	toParts := func(tag string) []string {
		return strings.Split(strings.TrimPrefix(tag, "v"), ".")
	}

	return recursiveTagLess(toParts(tagOne), toParts(tagTwo))
}

// getLatestEcrRepoTag gets latest semantically versioned tag from ECR repo
func getLatestEcrRepoTag(ctx context.Context, svc ecr.DescribeImagesAPIClient, name string) (string, error) {
	latest := "latest"
	latestPushedAt := time.Unix(0, 0)

	registry := "859852753396"

	res, err := svc.DescribeImages(ctx, &ecr.DescribeImagesInput{
		Filter:         &types.DescribeImagesFilter{TagStatus: "TAGGED"},
		RepositoryName: &name,
		RegistryId:     &registry,
	})
	if err != nil {
		return "", err
	}
	for _, image := range res.ImageDetails {
		for _, tag := range image.ImageTags {
			if strings.HasPrefix(tag, "v") {
				if image.ImagePushedAt.After(latestPushedAt) {
					latest = tag
					latestPushedAt = *image.ImagePushedAt
				}
			}
		}
	}
	return latest, nil
}

// getLatestGitRepoTag gets latest semantically versioned tag from remote GitHub repo
func getLatestGitRepoTag(ctx context.Context, token, name string) (string, error) {
	latest := "HEAD"

	remote := git.NewRemote(memory.NewStorage(), &gitConfig.RemoteConfig{
		Name: "origin",
		URLs: []string{
			fmt.Sprintf("https://Optherium:%s@github.com/Optherium/%s", token, name),
		},
	})
	list, err := remote.ListContext(ctx, &git.ListOptions{})
	if err != nil {
		return "", err
	}
	for _, ref := range list {
		if ref.Name().IsTag() && strings.HasPrefix(ref.Name().Short(), "v") {
			if tagLess(latest, ref.Name().Short()) {
				latest = ref.Name().Short()
			}
		}
	}
	return latest, nil
}
