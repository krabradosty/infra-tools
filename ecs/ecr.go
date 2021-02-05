package ecs

import (
	"context"
	"github.com/Optherium/ecs-deployer/config"
	awsConfig "github.com/aws/aws-sdk-go-v2/config"
	awsECR "github.com/aws/aws-sdk-go-v2/service/ecr"
	awsECRTypes "github.com/aws/aws-sdk-go-v2/service/ecr/types"
)

type Registry struct {
	awsClient *awsECR.Client
}

func NewRegistry() (*Registry, error) {
	gConf := config.GetConfig()
	awsConf, err := awsConfig.LoadDefaultConfig(context.Background())
	if err != nil {
		return nil, err
	}
	client := awsECR.NewFromConfig(awsConf, func(options *awsECR.Options) {
		options.Region = gConf.Region
		// Note: standard retry is configured by default
	})
	return &Registry{awsClient: client}, nil
}

func (c *Registry) TagImage(name, tag, newTag string) error {

	output, err := c.awsClient.BatchGetImage(context.Background(), &awsECR.BatchGetImageInput{
		RepositoryName: &name,
		ImageIds: []awsECRTypes.ImageIdentifier{
			{ImageTag: &tag},
		},
	})
	if err != nil {
		return err
	}
	_, err = c.awsClient.PutImage(context.Background(), &awsECR.PutImageInput{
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
