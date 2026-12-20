<?php
#[Route('/a')]
#[IsGranted('ROLE_A')]
function helper(): void {}

final class Handler
{
    #[Get('/b')]
    #[Response]
    private function list(): void {}

    public function closure(): callable
    {
        return #[Pure]
            #[Count] function (): void {};
    }
}
