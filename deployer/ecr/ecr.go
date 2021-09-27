package ecr

import (
	"context"
	"github.com/Optherium/ecs-deployer/deployer/config"
	awsConfig "github.com/aws/aws-sdk-go-v2/config"
	awsECR "github.com/aws/aws-sdk-go-v2/service/ecr"
	awsECRTypes "github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"time"
)

// It allows to tag image in ECR
type Registry struct {
	awsClient *awsECR.Client
}

func NewRegistry(ctx context.Context) (*Registry, error) {
	gConf := config.GetConfig()

	rCtx, cancel := context.WithTimeout(ctx, time.Duration(gConf.HTTPRequestTimeout)*time.Second)
	defer cancel()
	awsConf, err := awsConfig.LoadDefaultConfig(rCtx)
	if err != nil {
		return nil, err
	}
	client := awsECR.NewFromConfig(awsConf, func(options *awsECR.Options) {
		options.Region = gConf.Region
		// Note: standard retry is configured by default
	})
	return &Registry{awsClient: client}, nil
}

func (c *Registry) TagImage(ctx context.Context, name, tag, newTag string) error {
	gConf := config.GetConfig()
	rCtx, cancel := context.WithTimeout(ctx, time.Duration(gConf.HTTPRequestTimeout)*time.Second)
	defer cancel()

	output, err := c.awsClient.BatchGetImage(rCtx, &awsECR.BatchGetImageInput{
		RepositoryName: &name,
		ImageIds: []awsECRTypes.ImageIdentifier{
			{ImageTag: &tag},
		},
	})
	if err != nil {
		return err
	}
	rCtx, cancel = context.WithTimeout(ctx, time.Duration(gConf.HTTPRequestTimeout)*time.Second)
	defer cancel()
	_, err = c.awsClient.PutImage(rCtx, &awsECR.PutImageInput{
		RepositoryName:         &name,
		ImageTag:               &newTag,
		ImageDigest:            output.Images[0].ImageId.ImageDigest,
		ImageManifest:          output.Images[0].ImageManifest,
		ImageManifestMediaType: output.Images[0].ImageManifestMediaType,
	})
	if err != nil {
		return err
	}
	return nil
}
